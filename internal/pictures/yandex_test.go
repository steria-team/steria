package pictures

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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
	yandex := NewYandex("folder", "key")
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
	answer, sources, err := yandex.Research(context.Background(), "question")
	if err != nil || answer != "{}" || !reflect.DeepEqual(sources, []string{"https://a.example", "https://b.example"}) {
		test.Errorf("got %q, %q, %v", answer, sources, err)
	}
	if (*body)["tools"] == nil || (*body)["input"] != "question" || (*body)["model"] != "gpt://folder/aliceai-llm" {
		test.Errorf("unexpected body %v", *body)
	}

	unfinished, _ := yandexServer(test, "/responses", 200, `{"status":"incomplete","output":[]}`)
	if _, _, err := unfinished.Research(context.Background(), "question"); err == nil {
		test.Error("no error for an unfinished answer")
	}
}

func TestYandexPaint(test *testing.T) {
	const jpeg = "\xff\xd8\xff\xe0rest"
	encoded := base64.StdEncoding.EncodeToString([]byte(jpeg))
	yandex, body := yandexServer(test, "/images/generations", 200, `{"data":[{"b64_json":"`+encoded+`"}]}`)
	picture, err := yandex.Paint(context.Background(), "дом")
	if err != nil || string(picture) != jpeg {
		test.Errorf("got %q, %v", picture, err)
	}
	if (*body)["model"] != "art://folder/aliceai-image-art-3.0" || (*body)["size"] != "1024x1024" {
		test.Errorf("unexpected body %v", *body)
	}

	for _, reply := range []string{`{"data":[]}`, `{"data":[{"b64_json":"?"}]}`} {
		yandex, _ := yandexServer(test, "/images/generations", 200, reply)
		if _, err := yandex.Paint(context.Background(), "дом"); err == nil {
			test.Errorf("no error for %s", reply)
		}
	}
}

func TestYandexError(test *testing.T) {
	yandex, _ := yandexServer(test, "/images/generations", 400, `{"error":{"message":"bad size"}}`)
	_, err := yandex.Paint(context.Background(), "дом")
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "bad size") || strings.Contains(err.Error(), "Api-Key") {
		test.Errorf("unexpected error %v", err)
	}
}

func TestYandexFindPhotos(test *testing.T) {
	const found = `<?xml version="1.0" encoding="utf-8"?><yandexsearch version="1.0"><request/><response><results><grouping>
		<group><doc><url>https://a.example/a.jpg</url><image-properties><thumbnail-link>https://t.example/a</thumbnail-link>
			<html-link>https://a.example/page</html-link><image-link>https://a.example/full.jpg</image-link></image-properties></doc></group>
		<group><doc><url>https://b.example/b.jpg</url></doc></group></grouping></results></response></yandexsearch>`
	const failed = `<yandexsearch><response><error code="15">Ничего нет</error></response></yandexsearch>`
	answer := func(xml string) *Yandex {
		yandex, _ := yandexServer(test, "/image/search", 200, `{"rawData":"`+base64.StdEncoding.EncodeToString([]byte(xml))+`"}`)
		yandex.searchURL = yandex.url
		return yandex
	}
	photos, err := answer(found).FindPhotos(context.Background(), "дом")
	want := []WebPhoto{
		{Image: "https://a.example/full.jpg", Thumbnail: "https://t.example/a", Page: "https://a.example/page"},
		{Image: "https://b.example/b.jpg", Page: "https://b.example/b.jpg"},
	}
	if err != nil || !reflect.DeepEqual(photos, want) {
		test.Errorf("got %+v, %v", photos, err)
	}
	if _, err := answer(failed).FindPhotos(context.Background(), "дом"); err == nil || !strings.Contains(err.Error(), "Ничего нет") {
		test.Errorf("unexpected error %v", err)
	}
}

func TestYandexStudy(test *testing.T) {
	yandex, body := yandexServer(test, "/chat/completions", 200, `{"choices":[{"message":{"content":"ответ"}}]}`)
	answer, err := yandex.Study(context.Background(), "что это", [][]byte{[]byte("a"), []byte("b")})
	if err != nil || answer != "ответ" || (*body)["model"] != "gpt://folder/qwen3.6-35b-a3b" {
		test.Errorf("got %q, %v, body %v", answer, err, *body)
	}
	encoded, _ := json.Marshal(*body)
	for _, part := range []string{`"text":"что это"`, `"url":"data:image/jpeg;base64,YQ=="`, `"url":"data:image/jpeg;base64,Yg=="`} {
		if !strings.Contains(string(encoded), part) {
			test.Errorf("the request lacks %s: %s", part, encoded)
		}
	}
	if answer, err := yandex.Review(context.Background(), "проверь"); err != nil || answer != "ответ" || (*body)["model"] != "gpt://folder/aliceai-llm" {
		test.Errorf("got %q, %v, body %v", answer, err, *body)
	}
}
