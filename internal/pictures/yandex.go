package pictures

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	yandexURL        = "https://ai.api.cloud.yandex.net/v1"
	yandexTextModel  = "aliceai-llm"
	yandexImageModel = "aliceai-image-art-3.0"
	// The only size that the documentation shows.
	yandexSize = "1024x1024"

	maxAnswer = 40 << 20
)

// Yandex is Yandex AI Studio, both the Researcher and the Painter.
type Yandex struct {
	// Folder is the ID of the cloud folder that pays for the requests.
	Folder string
	Key    string

	url    string
	client *http.Client
}

func NewYandex(folder, key string) *Yandex {
	return &Yandex{Folder: folder, Key: key, url: yandexURL, client: &http.Client{Timeout: 5 * time.Minute}}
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
	if err := yandex.post(ctx, "/responses", body, &reply); err != nil {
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

func (yandex *Yandex) Paint(ctx context.Context, prompt string) ([]byte, error) {
	var reply struct {
		Data []struct {
			Base64 string `json:"b64_json"`
		}
	}
	err := yandex.post(ctx, "/images/generations", map[string]any{
		"model": "art://" + yandex.Folder + "/" + yandexImageModel, "prompt": prompt, "size": yandexSize,
	}, &reply)
	if err != nil {
		return nil, err
	}
	if len(reply.Data) == 0 || reply.Data[0].Base64 == "" {
		return nil, errors.New("no picture in the answer")
	}
	return base64.StdEncoding.DecodeString(reply.Data[0].Base64)
}

func (yandex *Yandex) post(ctx context.Context, path string, body, reply any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, yandex.url+path, bytes.NewReader(encoded))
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
		return fmt.Errorf("%s: %s: %.500s", path, response.Status, answer)
	}
	if err := json.Unmarshal(answer, reply); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
