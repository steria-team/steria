// Package auth lets visitors sign in with an account they already have. The
// server keeps nothing about them: whatever it has to remember travels in
// signed tokens.
//
// The app makes a secret verifier and opens Start with its hash. After the
// provider has recognised the visitor, Finish sends them back to the app with a
// ticket. Only the app that has the verifier can exchange the ticket for a
// session, so a ticket from someone else's browser is of no use.
package auth

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	stateLife   = 15 * time.Minute
	ticketLife  = 5 * time.Minute
	SessionLife = 90 * 24 * time.Hour
)

// The purposes of tokens, so that one cannot be used in place of another.
const (
	forState   = "state"
	forTicket  = "ticket"
	forSession = "session"
)

var ErrInvalid = errors.New("invalid or expired")

type Service struct {
	providers []Provider
	callback  string
	app       string
	perDay    int
	owner     string
	key       []byte
	now       func() time.Time

	mutex sync.Mutex
	day   string
	used  map[string]int
}

type claims struct {
	Provider  string `json:"p,omitempty"`
	Challenge string `json:"c,omitempty"`
	User      string `json:"u,omitempty"`
	Login     string `json:"l,omitempty"`
	Expires   int64  `json:"e"`
}

// New needs the address of the page that Finish is served at, the address of
// the app to return to, and how many drawings a visitor may start a day. The
// owner, a login at Yandex, has no limits; it may be empty.
func New(providers []Provider, callback, app string, perDay int, owner string) (*Service, error) {
	if len(providers) == 0 {
		return nil, errors.New("no providers")
	}
	if address, err := url.Parse(app); err != nil || address.Host == "" {
		return nil, fmt.Errorf("invalid address of the app %q", app)
	}
	var secrets []string
	for _, provider := range providers {
		secrets = append(secrets, provider.Secret)
	}
	// Survives restarts without one more setting. A new secret signs everyone out.
	key, err := hkdf.Key(sha256.New, []byte(strings.Join(secrets, "\n")), nil, "steria sign-in v1", sha256.Size)
	if err != nil {
		return nil, err
	}
	return &Service{
		providers: providers, callback: callback, app: app, perDay: perDay, owner: plain(owner),
		key: key, now: time.Now, used: map[string]int{},
	}, nil
}

// Providers lists the names to offer to the visitor.
func (service *Service) Providers() []string {
	var names []string
	for _, provider := range service.providers {
		names = append(names, provider.Name)
	}
	return names
}

func (service *Service) provider(name string) (Provider, bool) {
	for _, provider := range service.providers {
		if provider.Name == name {
			return provider, true
		}
	}
	return Provider{}, false
}

// Start returns the page of the provider to send the visitor to. The challenge
// is the SHA-256 of the verifier in unpadded base64url.
// OwnerProviderNames exposes only the already configured Yandex owner path.
// Do not invent a new account or change the signing key.
func (service *Service) OwnerProviderNames() []string {
	if service.owner == "" {
		return []string{}
	}
	if _, ok := service.provider("yandex"); !ok {
		return []string{}
	}
	return []string{"yandex"}
}
func (service *Service) StartOwnerOnly(name, challenge string) (string, error) {
	if name != "yandex" || len(service.OwnerProviderNames()) != 1 {
		return "", ErrInvalid
	}
	return service.Start(name, challenge)
}

func (service *Service) Start(name, challenge string) (string, error) {
	provider, ok := service.provider(name)
	sum, err := base64.RawURLEncoding.DecodeString(challenge)
	if !ok || err != nil || len(sum) != sha256.Size {
		return "", ErrInvalid
	}
	state := service.sign(forState, claims{Provider: name, Challenge: challenge}, stateLife)
	return provider.address(service.callback, state), nil
}

// Finish handles the return from the provider. It always gives an address in
// the app, with an error for the log if the visitor is not signed in.
func (service *Service) Finish(ctx context.Context, query url.Values) (string, error) {
	return service.finish(ctx, query, false)
}

// FinishYandex lets in everybody who comes from Yandex: the owner and guests.
func (service *Service) FinishYandex(ctx context.Context, query url.Values) (string, error) {
	started, err := service.verify(forState, query.Get("state"))
	if err == nil && started.Provider != "yandex" {
		return service.back("signin_error", "expired"), ErrInvalid
	}
	return service.finish(ctx, query, false)
}
func (service *Service) FinishOwnerOnly(ctx context.Context, query url.Values) (string, error) {
	return service.finish(ctx, query, true)
}
func (service *Service) finish(ctx context.Context, query url.Values, onlyOwner bool) (string, error) {
	started, err := service.verify(forState, query.Get("state"))
	if err != nil {
		return service.back("signin_error", "expired"), fmt.Errorf("state: %w", err)
	}
	if onlyOwner && (started.Provider != "yandex" || len(service.OwnerProviderNames()) != 1) {
		return service.back("signin_error", "owner_required"), ErrInvalid
	}
	code := query.Get("code")
	if code == "" {
		// The visitor pressed Cancel, or the client is set up wrong.
		return service.back("signin_error", "denied"), fmt.Errorf("%s refused: %.100q", started.Provider, query.Get("error"))
	}
	provider, ok := service.provider(started.Provider)
	if !ok {
		return service.back("signin_error", "expired"), ErrInvalid
	}
	id, login, err := provider.identify(ctx, code, service.callback)
	if err != nil {
		return service.back("signin_error", "failed"), err
	}
	// Enough to tell visitors apart, and says nothing about who they are.
	user := hex.EncodeToString(service.mac("user", provider.Name+":"+id)[:16])
	ticket := claims{User: user, Challenge: started.Challenge}
	if login != "" {
		ticket.Login = service.login(provider.Name, login)
	}
	if onlyOwner && !service.ownerLogin(ticket.Login) {
		return service.back("signin_error", "owner_required"), ErrInvalid
	}
	return service.back("signin", service.sign(forTicket, ticket, ticketLife)), nil
}

func (service *Service) back(key, value string) string {
	address, _ := url.Parse(service.app)
	query := address.Query()
	query.Set(key, value)
	address.RawQuery = query.Encode()
	return address.String()
}

// Exchange turns a ticket into a session.
func (service *Service) Exchange(ticket, verifier string) (string, error) {
	return service.exchange(ticket, verifier, false)
}

// ExchangeYandex accepts a ticket of the owner or of a guest from Yandex.
func (service *Service) ExchangeYandex(ticket, verifier string) (string, error) {
	if granted, err := service.verify(forTicket, ticket); err != nil || granted.Login == "" {
		return "", ErrInvalid
	}
	return service.exchange(ticket, verifier, false)
}
func (service *Service) ExchangeOwnerOnly(ticket, verifier string) (string, error) {
	return service.exchange(ticket, verifier, true)
}
func (service *Service) exchange(ticket, verifier string, onlyOwner bool) (string, error) {
	granted, err := service.verify(forTicket, ticket)
	if err != nil {
		return "", err
	}
	if onlyOwner && !service.ownerLogin(granted.Login) {
		return "", ErrInvalid
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(challenge), []byte(granted.Challenge)) != 1 {
		return "", ErrInvalid
	}
	return service.sign(forSession, claims{User: granted.User, Login: granted.Login}, SessionLife), nil
}

// User returns whose session it is.
func (service *Service) User(session string) (string, bool) {
	known, err := service.verify(forSession, session)
	return known.User, err == nil
}

// Yandex tells whether somebody signed in with Yandex: only there visitors have
// logins. Sessions from Google of the time before the owner mode do not count.
func (service *Service) Yandex(session string) bool {
	known, err := service.verify(forSession, session)
	return err == nil && known.User != "" && known.Login != ""
}

// Owner tells whether it is a session of the owner. A change of the owner works
// at once, also for those who have already signed in.
func (service *Service) Owner(session string) bool {
	known, err := service.verify(forSession, session)
	return err == nil && known.User != "" && service.ownerLogin(known.Login)
}
func (service *Service) ownerLogin(login string) bool {
	return service.owner != "" && subtle.ConstantTimeCompare([]byte(login), []byte(service.login("yandex", service.owner))) == 1
}

func (service *Service) login(provider, login string) string {
	return hex.EncodeToString(service.mac("login", provider+":"+plain(login))[:16])
}

// plain gives one spelling to a login at Yandex, where Ivan.Petrov,
// ivan-petrov and ivan-petrov@yandex.ru are the same person.
func plain(login string) string {
	login, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(login)), "@")
	return strings.ReplaceAll(login, ".", "-")
}

// Allowed tells whether the visitor may start one more drawing today (UTC). The
// count starts again when the server does; the limit for all visitors does not.
func (service *Service) Allowed(user string) bool {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if today := service.now().UTC().Format(time.DateOnly); service.day != today {
		service.day, service.used = today, map[string]int{}
	}
	return service.used[user] < service.perDay
}

// Count records a started drawing.
func (service *Service) Count(user string) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	service.used[user]++
}

func (service *Service) mac(purpose, text string) []byte {
	mac := hmac.New(sha256.New, service.key)
	mac.Write([]byte(purpose + "\n" + text))
	return mac.Sum(nil)
}

func (service *Service) sign(purpose string, content claims, life time.Duration) string {
	content.Expires = service.now().Add(life).Unix()
	data, _ := json.Marshal(content)
	text := base64.RawURLEncoding.EncodeToString(data)
	return text + "." + base64.RawURLEncoding.EncodeToString(service.mac(purpose, text))
}

func (service *Service) verify(purpose, token string) (claims, error) {
	text, signature, _ := strings.Cut(token, ".")
	given, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || !hmac.Equal(given, service.mac(purpose, text)) {
		return claims{}, ErrInvalid
	}
	data, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		return claims{}, ErrInvalid
	}
	var content claims
	if json.Unmarshal(data, &content) != nil || service.now().Unix() >= content.Expires {
		return claims{}, ErrInvalid
	}
	return content, nil
}
