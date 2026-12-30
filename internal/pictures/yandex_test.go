package pictures

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// yandexServer answers every request with reply and keeps the last request body.
func yandexServer(test *testing.T, path string, status int, reply string) (*Yandex, *map[string]any) {
	test.Helper()
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != path || request.Header.Get("Authorization") != "Api-Key key" ||
			request.Header.Get("OpenAI-Project") != "folder" {
			test.Errorf("unexpected request %s %v", request.URL, request.Header)
		}
		body = nil
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			test.Error(err)
		}
		writer.WriteHeader(status)
		writer.Write([]byte(reply))
	}))
	test.Cleanup(server.Close)
	yandex := NewYandex("folder", "key", "1024x1024")
	yandex.url = server.URL
	return yandex, &body
}

func TestYandexResearch(test *testing.T) {
	yandex, body := yandexServer(test, "/responses", 200, `{"status":"completed","output":[
		{"type":"web_search_call","status":"completed"},
		{"type":"message","content":[{"type":"output_text","text":"{}","annotations":[
			{"type":"url_citation","url":"https://a.example"},
			{"type":"url_citation","url":"https://b.example"},
			{"type":"url_citation","url":"https://a.example"}]}]}]}`)
	answer, sources, err := yandex.Research(context.Background(), "question", true)
	if err != nil || answer != "{}" || !reflect.DeepEqual(sources, []string{"https://a.example", "https://b.example"}) {
		test.Errorf("got %q, %q, %v", answer, sources, err)
	}
	if (*body)["tools"] == nil || (*body)["input"] != "question" || (*body)["model"] != "gpt://folder/aliceai-llm" {
		test.Errorf("unexpected body %v", *body)
	}
	if _, _, err := yandex.Research(context.Background(), "question", false); err != nil || (*body)["tools"] != nil {
		test.Errorf("no search was asked for, got body %v, error %v", *body, err)
	}

	unfinished, _ := yandexServer(test, "/responses", 200, `{"status":"incomplete","output":[]}`)
	if _, _, err := unfinished.Research(context.Background(), "question", true); err == nil {
		test.Error("no error for an unfinished answer")
	}
}

func TestYandexPaint(test *testing.T) {
	const jpeg = "\xff\xd8\xff\xe0rest"
	encoded := base64.StdEncoding.EncodeToString([]byte(jpeg))
	yandex, body := yandexServer(test, "/images/generations", 200, `{"data":[{"b64_json":"`+encoded+`"}]}`)
	picture, err := yandex.Paint(context.Background(), "дом")
	if err != nil || string(picture.Data) != jpeg || picture.MIME != "image/jpeg" {
		test.Errorf("got %+v, %v", picture, err)
	}
	if (*body)["model"] != "art://folder/aliceai-image-art-3.0" || (*body)["size"] != "1024x1024" {
		test.Errorf("unexpected body %v", *body)
	}

	page := base64.StdEncoding.EncodeToString([]byte("<html></html>"))
	for _, reply := range []string{`{"data":[]}`, `{"data":[{"b64_json":"` + page + `"}]}`} {
		yandex, _ := yandexServer(test, "/images/generations", 200, reply)
		if _, err := yandex.Paint(context.Background(), "дом"); err == nil {
			test.Errorf("no error for %s", reply)
		}
	}
}

func TestYandexError(test *testing.T) {
	yandex, _ := yandexServer(test, "/images/generations", 400, `{"error":{"message":"bad size"}}`)
	_, err := yandex.Paint(context.Background(), "дом")
	if err == nil || !strings.Contains(err.Error(), "bad size") || strings.Contains(err.Error(), "Api-Key") {
		test.Errorf("unexpected error %v", err)
	}
}
