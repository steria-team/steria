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
	"sync/atomic"
	"testing"
	"time"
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
	if errors.Is(err, ErrRefused) || category(err) != "provider_request" || strings.Contains(err.Error(), "bad size") || strings.Contains(err.Error(), "Api-Key") {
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
	if (*body)["reasoning_effort"] != "none" || (*body)["max_completion_tokens"] != float64(visionCompletionTokens) {
		test.Fatalf("Qwen must have explicit bounded non-reasoning completion: %v", *body)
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
	if (*body)["reasoning_effort"] != nil || (*body)["max_completion_tokens"] != nil {
		test.Fatalf("Alice's text request contract changed: %v", *body)
	}
}

func TestYandexChatFailureContracts(t *testing.T) {
	for _, test := range []struct{ reply, want string }{
		{`{"choices":[]}`, "provider_empty_answer"},
		{`{"choices":[{"message":{"content":"  "},"finish_reason":"stop"}]}`, "provider_empty_answer"},
		{`{"choices":[{"message":{"content":"{\"matching\":[1]}"},"finish_reason":"length"}]}`, "provider_truncated_answer"},
		{`{"choices":[{"message":{"content":"partial private text"},"finish_reason":"content_filter"}]}`, "refused"},
		{`{"choices":[{"message":{"refusal":"private policy explanation"},"finish_reason":"stop"}]}`, "refused"},
		{`{"choices":[{"message":{},"finish_reason":"tool_calls"}]}`, "provider_unexpected_finish"},
		{`{"choices":[{"message":{"content":[1]}}]}`, "invalid_schema"},
		{`{"choices":`, "invalid_response"},
	} {
		yandex, _ := yandexServer(t, "/chat/completions", 200, test.reply)
		answer, err := yandex.Study(context.Background(), "private prompt", [][]byte{[]byte("a")})
		if answer != "" || category(err) != test.want {
			t.Errorf("unexpected answer/category: %q %q, wanted %s", answer, category(err), test.want)
		}
	}
}

func TestYandexImageRefusalAndPromptContracts(t *testing.T) {
	for _, test := range []struct{ reply, want string }{
		{`{"error":{"code":"INVALID_ARGUMENT","message":"bad size"}}`, "provider_request"},
		{`{"error":{"code":"content_filter","message":"private moderation details"}}`, "refused"},
		{`{"error":{"code":"image_content_policy_violation","message":"private moderation details"}}`, "refused"},
		{`{"error":{"message":"mention content_filter in an arbitrary error message"}}`, "provider_request"},
	} {
		yandex, _ := yandexServer(t, "/images/generations", 400, test.reply)
		_, err := yandex.Paint(context.Background(), "Архитектурная иллюстрация")
		if category(err) != test.want {
			t.Errorf("got %q wanted %s", category(err), test.want)
		}
	}
	yandex, body := yandexServer(t, "/images/generations", 200, `{"data":[]}`)
	if _, err := yandex.Paint(context.Background(), strings.Repeat("😀", 251)); category(err) != "invalid_prompt" || *body != nil {
		t.Fatalf("overlong UTF-16 prompt reached provider: %v %v", err, *body)
	}
	if _, err := yandex.Paint(context.Background(), "   "); category(err) != "invalid_prompt" || *body != nil {
		t.Fatalf("empty prompt reached provider: %v %v", err, *body)
	}
}

func TestYandexSafeProviderCodes(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"code":3,"message":"private input"}`, "invalid_argument"},
		{`{"status":"RESOURCE_EXHAUSTED","message":"secret"}`, "resource_exhausted"},
		{`{"error":{"code":"invalid_image_format","type":"invalid_request_error"}}`, "invalid_image_format"},
		{`{"code":3,"error":{"code":"content_filter"}}`, "content_filter"},
		{`{"error":{"code":"token-secret-123","message":"invalid_argument"}}`, ""},
		{`{"message":"rate_limit_exceeded"}`, ""},
	} {
		if got := safeProviderCode([]byte(tc.body)); got != tc.want {
			t.Errorf("got %q wanted %q", got, tc.want)
		}
	}
	yandex, _ := yandexServer(t, "/images/generations", 400, `{"code":3,"message":"PRIVATE_PROMPT_TOKEN"}`)
	_, err := yandex.Paint(context.Background(), "дом")
	d := diagnose("painting", err)
	if d.category != "provider_request" || d.httpStatus != 400 || d.providerCode != "invalid_argument" || d.operation != "paint" || strings.Contains(err.Error(), "PRIVATE_PROMPT_TOKEN") {
		t.Fatalf("bad safe diagnostic %+v %v", d, err)
	}
	yandex, _ = yandexServer(t, "/chat/completions", 200, `{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`)
	_, err = yandex.Study(context.Background(), "дом", [][]byte{[]byte("a")})
	d = diagnose("studying", err)
	if d.category != "provider_truncated_answer" || d.httpStatus != 200 || d.providerCode != "length" || d.operation != "chat" {
		t.Fatalf("bad chat diagnostic %+v", d)
	}
}

func TestYandexPaintConcurrencyGate(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.Write([]byte(`{"data":[{"b64_json":"YQ=="}]}`))
	}))
	defer server.Close()
	defer close(release)
	y := NewYandex("folder", "key")
	y.url = server.URL
	done := make(chan error, 2)
	go func() { _, err := y.Paint(context.Background(), "дом"); done <- err }()
	<-entered
	go func() { _, err := y.Paint(context.Background(), "дом"); done <- err }()
	select {
	case <-entered:
		t.Fatal("two image requests reached provider simultaneously")
	case <-time.After(30 * time.Millisecond):
	}
	release <- struct{}{}
	<-entered
	release <- struct{}{}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestYandexPaintSafeParameterDiagnostics(t *testing.T) {
	for _, tc := range []struct{ parameter, want string }{{"prompt", "prompt"}, {"model", "model"}, {"size", "size"}, {"user-secret", ""}, {"prompt.data", ""}} {
		y, _ := yandexServer(t, "/images/generations", 400, `{"error":{"type":"invalid_request_error","param":"`+tc.parameter+`","message":"private content"}}`)
		_, err := y.Paint(context.Background(), "Фасад")
		d := diagnose("painting", err)
		if d.providerParameter != tc.want || d.providerCode != "invalid_request_error" || d.category != "provider_request" || strings.Contains(err.Error(), "private content") {
			t.Fatal(d, err)
		}
	}
}

func TestYandexExtractBuildingTypedRefusalNoRetry(t *testing.T) {
	for _, tc := range []struct {
		name, reply, cause string
		status             int
	}{
		{"message", `{"choices":[{"message":{"refusal":"PRIVATE_REFUSAL_TEXT"},"finish_reason":"stop"}]}`, "message_refusal", 200},
		{"finish", `{"choices":[{"message":{"content":"PRIVATE_PARTIAL_CONTENT"},"finish_reason":"content_filter"}]}`, "finish_reason_content_filter", 200},
		{"http", `{"error":{"code":"content_policy_violation","message":"PRIVATE_PROVIDER_BODY"}}`, "provider_http_policy", 400},
		{"both", `{"choices":[{"message":{"refusal":"PRIVATE_REFUSAL_TEXT"},"finish_reason":"content_filter"}]}`, "message_refusal", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.reply))
			}))
			defer server.Close()
			y := NewYandex("folder", "key")
			y.url = server.URL
			got, err := y.ExtractBuilding(t.Context(), "PRIVATE_PROMPT")
			var e *statusError
			if got != "" || category(err) != "refused" || !errors.As(err, &e) || e.refusalCause != tc.cause || e.operation != "chat" || e.code != tc.status || calls.Load() != 1 || strings.Contains(err.Error(), "PRIVATE_") {
				t.Fatalf("answer=%q err=%v status=%+v calls=%d", got, err, e, calls.Load())
			}
		})
	}
}
