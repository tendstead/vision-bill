package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func jsonServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestContextSize(t *testing.T) {
	ctx := context.Background()
	catalog := jsonServer(t, `{"data":[
		{"id":"loaded","meta":{"n_ctx":8192},"status":{"value":"loaded","args":["--ctx-size","16384"]}},
		{"id":"unloaded","status":{"value":"unloaded","args":["--host","x","--ctx-size","4096"]}},
		{"id":"model-default","status":{"args":["--ctx-size","0"]}},
		{"id":"vllm","max_model_len":32768},
		{"id":"other","status":"ready","meta":{"n_ctx":null}}]}`)
	openai := NewOpenAI(catalog, "key", 0, time.Second)
	for model, want := range map[string]int{"loaded": 8192, "unloaded": 4096, "model-default": 0, "vllm": 32768, "other": 0, "missing": 0} {
		if n := openai.ContextSize(ctx, model); n != want {
			t.Errorf("%s: %d, want %d", model, n, want)
		}
	}
	ollama := NewOllama(jsonServer(t, `{"model_info":{"general.architecture":"llava","llava.context_length":4096}}`), 0, time.Second)
	if n := ollama.ContextSize(ctx, "m"); n != 0 {
		t.Errorf("chosen by Ollama: %d", n)
	}
	for requested, want := range map[int]int{2048: 2048, 16384: 4096} {
		ollama.SetContextSize(requested)
		if n := ollama.ContextSize(ctx, "m"); n != want {
			t.Errorf("requested %d: %d, want %d", requested, n, want)
		}
	}
}

func TestCutOffAnswerPointsToTheContext(t *testing.T) {
	const answer = `{\"merchant_name\":\"Sh`
	for name, p := range map[string]Provider{
		"ollama": NewOllama(jsonServer(t, `{"message":{"content":"`+answer+`"},"done_reason":"length"}`), 0, time.Second),
		"openai": NewOpenAI(jsonServer(t, `{"choices":[{"message":{"content":"`+answer+`"},"finish_reason":"length"}]}`), "key", 0, time.Second),
		"empty":  NewOpenAI(jsonServer(t, `{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`), "key", 0, time.Second),
	} {
		_, err := Analyse(context.Background(), p, "m", testImages("a.png"), nil, PromptOptions{}, ChatOptions{})
		if err == nil || !ContextTooSmall(err.Error()) || !strings.Contains(err.Error(), "cut off") {
			t.Errorf("%s: %v", name, err)
		}
	}
	complete := NewOpenAI(jsonServer(t, `{"choices":[{"message":{"content":"no JSON"},"finish_reason":"stop"}]}`), "key", 0, time.Second)
	_, err := Analyse(context.Background(), complete, "m", testImages("a.png"), nil, PromptOptions{}, ChatOptions{})
	if err == nil || ContextTooSmall(err.Error()) {
		t.Errorf("a complete invalid answer is not a context problem: %v", err)
	}
}
