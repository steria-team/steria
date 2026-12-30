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
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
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
)

// Yandex is Yandex AI Studio, a Studio.
type Yandex struct {
	// Folder is the ID of the cloud folder that pays for the requests.
	Folder string
	Key    string

	url       string
	searchURL string
	client    *http.Client
}

func NewYandex(folder, key string) *Yandex {
	return &Yandex{Folder: folder, Key: key, url: yandexURL, searchURL: yandexSearchURL, client: &http.Client{Timeout: 5 * time.Minute}}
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
	var reply struct {
		Choices []struct {
			Message struct {
				Content string
				Refusal string
			}
			FinishReason string `json:"finish_reason"`
		}
	}
	err := yandex.post(ctx, yandex.url+"/chat/completions", map[string]any{
		"model": "gpt://" + yandex.Folder + "/" + model, "temperature": 0.2,
		"messages": []map[string]any{{"role": "user", "content": content}},
	}, &reply)
	if err != nil {
		return "", err
	}
	if len(reply.Choices) == 0 {
		return "", errProviderEmpty
	}
	choice := reply.Choices[0]
	if strings.TrimSpace(choice.Message.Refusal) != "" || choice.FinishReason == "content_filter" {
		return "", errProviderFiltered
	}
	switch choice.FinishReason {
	case "length":
		return "", errProviderTruncated
	case "", "stop":
		// The older compatible API occasionally omitted finish_reason.
	default:
		return "", errProviderUnexpectedFinish
	}
	if strings.TrimSpace(choice.Message.Content) == "" {
		return "", errProviderEmpty
	}
	return choice.Message.Content, nil
}

func (yandex *Yandex) Research(ctx context.Context, prompt string) (string, []string, error) {
	body := map[string]any{
		"model": "gpt://" + yandex.Folder + "/" + yandexTextModel, "input": prompt, "temperature": 0.2,
		"tools": []map[string]string{{"type": "web_search"}},
	}
	var reply struct {
		Status string
		Output []struct {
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
		return "", nil, fmt.Errorf("%s: the answer is %q", yandexTextModel, reply.Status)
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
	return answer.String(), sources, nil
}

// validImagePrompt honors the documented 500 character limit. The UTF-16
// check is conservative for astral characters in compatible clients.
func validImagePrompt(prompt string) bool {
	return strings.TrimSpace(prompt) != "" && utf8.ValidString(prompt) &&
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
			return nil, errProviderFiltered
		}
		return nil, err
	}
	if len(reply.Data) == 0 || reply.Data[0].Base64 == "" {
		return nil, errProviderEmpty
	}
	return base64.StdEncoding.DecodeString(reply.Data[0].Base64)
}

// statusError is an answer that is not OK.
type statusError struct {
	address string
	code    int
	answer  string
}

// Inspect only documented, allowlisted structured codes; never guess by
// substring matching arbitrary message text or expose the provider payload.
func (err *statusError) contentFiltered() bool {
	var reply struct {
		Error struct{ Code string } `json:"error"`
	}
	if json.Unmarshal([]byte(err.answer), &reply) != nil {
		return false
	}
	switch reply.Error.Code {
	case "content_filter", "image_content_policy_violation", "content_policy_violation":
		return true
	default:
		return false
	}
}

func (err *statusError) Error() string {
	return fmt.Sprintf("%s: %d %s: %.500s", err.address, err.code, http.StatusText(err.code), err.answer)
}

func (yandex *Yandex) post(ctx context.Context, address string, body, reply any) error {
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
	response, err := yandex.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK {
		return &statusError{address: address, code: response.StatusCode, answer: string(answer)}
	}
	if err := json.Unmarshal(answer, reply); err != nil {
		return fmt.Errorf("%s: %w", address, err)
	}
	return nil
}
