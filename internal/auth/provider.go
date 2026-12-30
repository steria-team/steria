package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider is a service that knows the visitor, with the OAuth client that was
// registered there for this server.
type Provider struct {
	Name     string
	ClientID string
	Secret   string

	// Where the visitor signs in.
	page string
	// Where the server turns the code from the visitor into an access token.
	token string
	// Where the server learns whose access token it is.
	info   string
	scheme string
	field  string
	scope  string
}

func Google(clientID, secret string) Provider {
	return Provider{
		Name: "google", ClientID: clientID, Secret: secret,
		page:   "https://accounts.google.com/o/oauth2/v2/auth",
		token:  "https://oauth2.googleapis.com/token",
		info:   "https://openidconnect.googleapis.com/v1/userinfo",
		scheme: "Bearer", field: "sub",
		// Google wants email or profile next to openid. The email is not used.
		scope: "openid email",
	}
}

func Yandex(clientID, secret string) Provider {
	return Provider{
		Name: "yandex", ClientID: clientID, Secret: secret,
		page:   "https://oauth.yandex.ru/authorize",
		token:  "https://oauth.yandex.ru/token",
		info:   "https://login.yandex.ru/info?format=json",
		scheme: "OAuth", field: "id",
	}
}

func (provider Provider) address(redirect, state string) string {
	query := url.Values{
		"response_type": {"code"},
		"client_id":     {provider.ClientID},
		"redirect_uri":  {redirect},
		"state":         {state},
	}
	if provider.scope != "" {
		query.Set("scope", provider.scope)
	}
	return provider.page + "?" + query.Encode()
}

var client = &http.Client{Timeout: 5 * time.Second}

// identify returns the permanent identifier of the visitor at the provider, and
// the login if the provider has them. Both requests go straight to the
// provider, so the answers can be trusted.
func (provider Provider) identify(ctx context.Context, code, redirect string) (id, login string, err error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {provider.ClientID},
		"client_secret": {provider.Secret},
		"redirect_uri":  {redirect},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.token, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var granted struct {
		AccessToken string `json:"access_token"`
	}
	if err := fetch(request, &granted); err != nil {
		return "", "", fmt.Errorf("%s token: %w", provider.Name, err)
	}
	if granted.AccessToken == "" {
		return "", "", fmt.Errorf("%s token: empty", provider.Name)
	}

	request, err = http.NewRequestWithContext(ctx, http.MethodGet, provider.info, nil)
	if err != nil {
		return "", "", err
	}
	request.Header.Set("Authorization", provider.scheme+" "+granted.AccessToken)
	var person map[string]any
	if err := fetch(request, &person); err != nil {
		return "", "", fmt.Errorf("%s user: %w", provider.Name, err)
	}
	id, _ = person[provider.field].(string)
	if id == "" {
		return "", "", errors.New(provider.Name + " user: no identifier")
	}
	login, _ = person["login"].(string)
	return id, login, nil
}

func fetch(request *http.Request, answer any) error {
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK {
		// The error code tells a wrong secret from an expired code.
		var problem struct {
			Error string `json:"error"`
		}
		json.Unmarshal(body, &problem)
		return fmt.Errorf("status %d %.100q", response.StatusCode, problem.Error)
	}
	return json.Unmarshal(body, answer)
}
