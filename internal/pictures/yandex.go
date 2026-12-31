package pictures

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/citymap"
)

const (
	yandexURL       = "https://ai.api.cloud.yandex.net/v1"
	yandexSearchURL = "https://searchapi.api.cloud.yandex.net/v2"
	yandexTextModel = "aliceai-llm"
	// Accepts photos, unlike the Alice models.
	yandexEyeModel   = "qwen3.6-35b-a3b"
	yandexImageModel = "aliceai-image-art-3.0"
	// The only size that the documentation shows.
	yandexSize = "1024x1024"

	maxAnswer = 40 << 20
	// Photo studies and reviews need at most a small JSON object, not an
	// open-ended chain of thought. This budget leaves ample room for all facts.
	visionCompletionTokens = 4096
)

// Yandex is Yandex AI Studio, a Studio.
type Yandex struct {
	// Folder is the ID of the cloud folder that pays for the requests.
	Folder string
	Key    string

	url                      string
	searchURL                string
	client                   *http.Client
	textSlots                chan struct{}
	imageSlots               chan struct{}
	searchSlots              chan struct{}
	webGate                  chan struct{}
	webNext, webBlockedUntil time.Time
	expenseMu                sync.Mutex
	expenses                 *AIExpenseLedger
	expenseRequired          bool
	expenseDir               string
	expenseRetryAt           time.Time
	expenseRetryDisabled     bool
	expenseClosed            bool
}

func NewYandex(folder, key string) *Yandex {
	return &Yandex{Folder: folder, Key: key, url: yandexURL, searchURL: yandexSearchURL, client: &http.Client{Timeout: 5 * time.Minute}, textSlots: make(chan struct{}, 2), imageSlots: make(chan struct{}, 1), searchSlots: make(chan struct{}, 2), webGate: make(chan struct{}, 1)}
}

func (yandex *Yandex) FindPhotos(ctx context.Context, query string) ([]WebPhoto, error) {
	var reply struct{ RawData []byte }
	err := yandex.post(ctx, yandex.searchURL+"/image/search", map[string]any{
		"query": map[string]string{
			"searchType": "SEARCH_TYPE_RU", "queryText": query, "familyMode": "FAMILY_MODE_STRICT",
		},
		"docsOnPage": 20,
		"folderId":   yandex.Folder,
	}, &reply)
	if err != nil {
		return nil, err
	}
	var found struct {
		Response struct {
			Error string `xml:"error"`
			Docs  []struct {
				URL   string `xml:"url"`
				Image struct {
					Link      string `xml:"image-link"`
					Page      string `xml:"html-link"`
					Thumbnail string `xml:"thumbnail-link"`
				} `xml:"image-properties"`
			} `xml:"results>grouping>group>doc"`
		} `xml:"response"`
	}
	if err := xml.Unmarshal(reply.RawData, &found); err != nil {
		return nil, fmt.Errorf("found photos: %w", err)
	}
	if found.Response.Error != "" && len(found.Response.Docs) == 0 {
		return nil, fmt.Errorf("found photos: %.200s", found.Response.Error)
	}
	var photos []WebPhoto
	for _, doc := range found.Response.Docs {
		photo := WebPhoto{Image: doc.Image.Link, Thumbnail: doc.Image.Thumbnail, Page: doc.Image.Page}
		if photo.Image == "" {
			photo.Image = doc.URL
		}
		if photo.Page == "" {
			photo.Page = doc.URL
		}
		photos = append(photos, photo)
	}
	return photos, nil
}

func (yandex *Yandex) Study(ctx context.Context, prompt string, photos [][]byte) (string, error) {
	content := []map[string]any{{"type": "text", "text": prompt}}
	for _, photo := range photos {
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{
			"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(photo),
		}})
	}
	return yandex.chat(ctx, yandexEyeModel, content)
}

func (yandex *Yandex) Review(ctx context.Context, prompt string) (string, error) {
	return yandex.chat(ctx, yandexTextModel, prompt)
}

// These errors are deliberately static: diagnostics never need response text,
// refusal text, or arbitrary provider error codes.
var (
	errProviderEmpty            = errors.New("provider returned no answer")
	errProviderTruncated        = errors.New("provider answer was truncated")
	errProviderFiltered         = errors.New("provider declined content")
	errProviderUnexpectedFinish = errors.New("provider did not return a final text answer")
	errProviderInvalidSchema    = errors.New("provider answer did not match expected schema")
	errInvalidPrompt            = errors.New("invalid image prompt")
)

func (yandex *Yandex) chat(ctx context.Context, model string, content any) (string, error) {
	return yandex.chatWithLimit(ctx, model, content, 0)
}

func (yandex *Yandex) ExtractBuilding(ctx context.Context, prompt string) (string, error) {
	return yandex.chatWithLimit(ctx, "aliceai-llm-flash", prompt, 1500)
}

func (yandex *Yandex) chatWithLimit(ctx context.Context, model string, content any, limit int) (string, error) {
	var reply struct {
		Choices []struct {
			Message struct {
				Content string
				Refusal string
			}
			FinishReason string `json:"finish_reason"`
		}
		Usage json.RawMessage `json:"usage"`
	}
	body := map[string]any{
		"model": "gpt://" + yandex.Folder + "/" + model, "temperature": 0.2,
		"messages": []map[string]any{{"role": "user", "content": content}},
	}
	if limit > 0 {
		body["max_completion_tokens"] = limit
	}
	if model == yandexEyeModel {
		// Qwen enables reasoning by default. For this bounded extraction task
		// reasoning can exhaust the completion before the JSON is produced.
		// Only Qwen receives these parameters; the Alice text/research APIs
		// keep their established contract.
		body["reasoning_effort"] = "none"
		body["max_completion_tokens"] = visionCompletionTokens
	}
	err := yandex.post(ctx, yandex.url+"/chat/completions", body, &reply)
	if err != nil {
		return "", err
	}
	if model == yandexEyeModel {
		if e := reportCanaryVisionUsage(ctx, reply.Usage); e != nil {
			return "", e
		}
	}
	if len(reply.Choices) == 0 {
		return "", responseIssue("chat", "empty_answer", errProviderEmpty)
	}
	choice := reply.Choices[0]
	if strings.TrimSpace(choice.Message.Refusal) != "" {
		return "", chatRefusal("message_refusal")
	}
	if choice.FinishReason == "content_filter" {
		return "", chatRefusal("finish_reason_content_filter")
	}
	switch choice.FinishReason {
	case "length":
		return "", responseIssue("chat", "length", errProviderTruncated)
	case "", "stop":
		// The older compatible API occasionally omitted finish_reason.
	default:
		return "", responseIssue("chat", "unexpected_finish", errProviderUnexpectedFinish)
	}
	if strings.TrimSpace(choice.Message.Content) == "" {
		return "", responseIssue("chat", "empty_answer", errProviderEmpty)
	}
	return choice.Message.Content, nil
}

func (yandex *Yandex) Research(ctx context.Context, prompt string) (_ string, _ []string, err error) {
	finish, err := yandex.acquireWebSearch(ctx)
	if err != nil {
		return "", nil, err
	}
	defer func() { finish(err) }()
	body := map[string]any{
		"model": "gpt://" + yandex.Folder + "/" + yandexTextModel, "input": prompt, "temperature": 0.2,
		"tools": []map[string]string{{"type": "web_search"}},
	}
	var reply struct {
		Status            string
		IncompleteDetails struct{ Reason string } `json:"incomplete_details"`
		Output            []struct {
			Type    string
			Content []struct {
				Type, Text  string
				Annotations []struct{ Type, URL string }
			}
		}
	}
	if err := yandex.post(ctx, yandex.url+"/responses", body, &reply); err != nil {
		return "", nil, err
	}
	if reply.Status != "completed" {
		switch reply.IncompleteDetails.Reason {
		case "content_filter":
			return "", nil, responseIssue("research", "content_filter", errProviderFiltered)
		case "max_output_tokens":
			return "", nil, responseIssue("research", "length", errProviderTruncated)
		default:
			return "", nil, responseIssue("research", "unexpected_finish", errProviderUnexpectedFinish)
		}
	}
	var answer strings.Builder
	var sources []string
	seen := make(map[string]bool)
	for _, item := range reply.Output {
		if item.Type != "message" {
			continue
		}
		for _, content := range item.Content {
			if content.Type != "output_text" {
				continue
			}
			answer.WriteString(content.Text)
			for _, note := range content.Annotations {
				if note.Type == "url_citation" && note.URL != "" && !seen[note.URL] {
					seen[note.URL] = true
					sources = append(sources, note.URL)
				}
			}
		}
	}
	if strings.TrimSpace(answer.String()) == "" {
		return "", nil, responseIssue("research", "empty_answer", errProviderEmpty)
	}
	return answer.String(), sources, nil
}

// validImagePrompt honors the documented 500 character limit. The UTF-16
// check is conservative for astral characters in compatible clients.
func validImagePrompt(prompt string) bool {
	return strings.TrimSpace(prompt) != "" && utf8.ValidString(prompt) &&
		!strings.ContainsFunc(prompt, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) &&
		utf8.RuneCountInString(prompt) <= maxPrompt &&
		len(utf16.Encode([]rune(prompt))) <= maxPrompt
}

func (yandex *Yandex) Paint(ctx context.Context, prompt string) ([]byte, error) {
	if !validImagePrompt(prompt) {
		return nil, errInvalidPrompt
	}
	var reply struct {
		Data []struct {
			Base64 string `json:"b64_json"`
		}
	}
	err := yandex.post(ctx, yandex.url+"/images/generations", map[string]any{
		"model": "art://" + yandex.Folder + "/" + yandexImageModel, "prompt": prompt, "size": yandexSize,
	}, &reply)
	if err != nil {
		// HTTP 400 INVALID_ARGUMENT can mean an invalid size/model/prompt as
		// well as moderation. Never treat every 400 as a content refusal.
		var status *statusError
		if errors.As(err, &status) && status.code == http.StatusBadRequest && status.contentFiltered() {
			return nil, fmt.Errorf("%w: %w", errProviderFiltered, err)
		}
		return nil, err
	}
	if len(reply.Data) == 0 || reply.Data[0].Base64 == "" {
		return nil, responseIssue("paint", "empty_answer", errProviderEmpty)
	}
	return base64.StdEncoding.DecodeString(reply.Data[0].Base64)
}

// statusError retains only safe, machine-readable metadata. The raw provider
// response and request URL are not retained, logged or exposed.
type statusError struct {
	code         int
	providerCode string
	refusalCause string
	parameter    string
	operation    string
	retryAfter   time.Duration
}

func responseIssue(operation, code string, cause error) error {
	return fmt.Errorf("%w: %w", cause, &statusError{code: http.StatusOK, operation: operation, providerCode: code})
}

// Only the structured presence of a refusal is retained, never its text.
func chatRefusal(cause string) error {
	return fmt.Errorf("%w: %w", errProviderFiltered, &statusError{
		code: http.StatusOK, operation: "chat", providerCode: "content_filter", refusalCause: cause,
	})
}
func (err *statusError) contentFiltered() bool {
	switch err.providerCode {
	case "content_filter", "image_content_policy_violation", "content_policy_violation":
		return true
	}
	return false
}
func (err *statusError) Error() string {
	if err.code == 0 {
		return "provider " + err.operation
	}
	return fmt.Sprintf("provider %s: HTTP %d %s (%s)", err.operation, err.code, http.StatusText(err.code), err.providerCode)
}

// Yandex publishes gRPC/REST codes and also returns OpenAI-compatible error
// envelopes. Accept only a fixed vocabulary from these structured fields;
// never infer from or preserve free-form error.message.
func safeProviderCode(raw []byte) string {
	var envelope struct {
		Code   json.RawMessage
		Status string
		Error  struct {
			Code         json.RawMessage
			Status, Type string
		}
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return ""
	}
	decode := func(value json.RawMessage) string {
		var name string
		if json.Unmarshal(value, &name) == nil {
			return strings.ToLower(name)
		}
		var number int
		if json.Unmarshal(value, &number) == nil {
			return map[int]string{1: "cancelled", 2: "unknown", 3: "invalid_argument", 4: "deadline_exceeded", 5: "not_found", 6: "already_exists", 7: "permission_denied", 8: "resource_exhausted", 9: "failed_precondition", 10: "aborted", 11: "out_of_range", 12: "unimplemented", 13: "internal", 14: "unavailable", 15: "data_loss", 16: "unauthenticated"}[number]
		}
		return ""
	}
	values := []string{decode(envelope.Error.Code), strings.ToLower(envelope.Error.Status), strings.ToLower(envelope.Error.Type), decode(envelope.Code), strings.ToLower(envelope.Status)}
	// Moderation takes priority even if another structured code is present.
	for _, code := range values {
		switch code {
		case "content_filter", "image_content_policy_violation", "content_policy_violation":
			return code
		}
	}
	for _, code := range values {
		switch code {
		case "cancelled", "unknown", "invalid_argument", "deadline_exceeded", "not_found", "already_exists", "permission_denied", "resource_exhausted", "failed_precondition", "aborted", "out_of_range", "unimplemented", "internal", "unavailable", "data_loss", "unauthenticated",
			"rate_limit_exceeded", "invalid_request_error", "invalid_prompt", "invalid_image", "invalid_image_format", "invalid_base64_image", "invalid_image_url", "image_too_large", "image_too_small", "image_parse_error", "image_file_too_large", "unsupported_image_media_type", "empty_image_file", "failed_to_download_image", "image_file_not_found", "insufficient_quota", "server_error":
			return code
		}
	}
	return ""
}

// Retain only known parameter names from structured provider errors. Do not
// parse or store arbitrary free-form provider messages (may contain prompts).
func safeProviderParameter(raw []byte) string {
	var response struct{ Error struct{ Param string } }
	if json.Unmarshal(raw, &response) != nil {
		return ""
	}
	switch response.Error.Param {
	case "prompt", "size", "model":
		return response.Error.Param
	}
	return ""
}
func safeRetryAfter(raw string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(raw); err == nil {
		if seconds >= 1 && seconds <= 15 {
			return time.Duration(seconds) * time.Second
		}
		return 0
	}
	if at, err := http.ParseTime(raw); err == nil {
		wait := at.Sub(now)
		if wait > 0 && wait <= 15*time.Second {
			return max(wait, time.Second)
		}
	}
	return 0
}
func providerOperation(address string) string {
	switch {
	case strings.HasSuffix(address, "/images/generations"):
		return "paint"
	case strings.HasSuffix(address, "/chat/completions"):
		return "chat"
	case strings.HasSuffix(address, "/responses"):
		return "research"
	case strings.HasSuffix(address, "/image/search"):
		return "photo_search"
	}
	return "unknown"
}

func (yandex *Yandex) post(ctx context.Context, address string, body, reply any) error {
	operation := providerOperation(address)
	slots := yandex.textSlots
	switch operation {
	case "paint":
		slots = yandex.imageSlots
	case "photo_search":
		slots = yandex.searchSlots
	}
	if slots != nil {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Api-Key "+yandex.Key)
	request.Header.Set("OpenAI-Project", yandex.Folder)
	// A unified research job may call only this bounded Flash extraction.
	var finishCall func(citymap.UnifiedCallOutcome) error
	if citymap.UnifiedProviderContext(ctx) {
		params, ok := body.(map[string]any)
		if !ok || operation != "chat" || params["model"] != "gpt://"+yandex.Folder+"/aliceai-llm-flash" || params["max_completion_tokens"] != 1500 || len(encoded) > 10000 {
			return errors.New("unbounded unified provider request")
		}
		var meterErr error
		finishCall, meterErr = citymap.ReserveUnifiedProviderCall(ctx, "flash_extract", 1300)
		if meterErr != nil {
			return meterErr
		}
	}
	finishExpense, err := yandex.beginAIExpense(ctx, yandex.aiSpec(operation, body))
	if err != nil {
		if finishCall != nil {
			if e := finishCall(citymap.UnifiedCallOutcome{NotDispatched: true}); e != nil {
				return e
			}
		}
		return err
	}
	// Never follow a redirect from a non-idempotent paid request. The
	// connector has one journal record for this potential billed dispatch.
	client := *yandex.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		if finishCall != nil {
			_ = finishCall(citymap.UnifiedCallOutcome{Unknown: true})
		}
		if meterErr := finishExpense(0, nil, true); meterErr != nil {
			return meterErr
		}
		return fmt.Errorf("%w: %w", err, &statusError{operation: operation})
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if meterErr := finishExpense(response.StatusCode, answer, err != nil || len(answer) > maxAnswer); meterErr != nil {
		if finishCall != nil {
			_ = finishCall(citymap.UnifiedCallOutcome{Unknown: true})
		}
		return meterErr
	}
	if finishCall != nil {
		usage := struct {
			Usage struct {
				Input  *int `json:"prompt_tokens"`
				Output *int `json:"completion_tokens"`
			} `json:"usage"`
		}{}
		if err == nil && len(answer) <= maxAnswer && response.StatusCode == http.StatusOK {
			if e := json.Unmarshal(answer, &usage); e != nil {
				usage.Usage.Input = nil
				usage.Usage.Output = nil
			}
		}
		if e := finishCall(citymap.UnifiedCallOutcome{HTTPStatus: response.StatusCode, Unknown: err != nil || len(answer) > maxAnswer, InputTokens: usage.Usage.Input, OutputTokens: usage.Usage.Output}); e != nil {
			return e
		}
	}
	if response.StatusCode != http.StatusOK {
		failure := &statusError{code: response.StatusCode, operation: operation}
		// If reading failed, the rejection body is not trustworthy: no retry.
		if err == nil && len(answer) <= maxAnswer {
			failure.providerCode = safeProviderCode(answer)
			if failure.contentFiltered() {
				failure.refusalCause = "provider_http_policy"
			}
			if operation == "paint" {
				failure.parameter = safeProviderParameter(answer)
			}
			failure.retryAfter = safeRetryAfter(response.Header.Get("Retry-After"), time.Now())
			if operation == "research" {
				failure.retryAfter = webRetryAfter(response.Header.Get("Retry-After"), time.Now())
			}
		}
		return failure
	}
	if err != nil {
		return responseIssue(operation, "response_read_error", err)
	}
	if len(answer) > maxAnswer {
		return responseIssue(operation, "response_too_large", errProviderTruncated)
	}
	if err := json.Unmarshal(answer, reply); err != nil {
		return responseIssue(operation, "invalid_json", invalidAnswer{err})
	}
	return nil
}
