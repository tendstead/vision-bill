package llm

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tendstead/vision-bill/internal/config"
)

func TestOllamaContextSize(t *testing.T) {
	stub := &ollamaStub{replies: []string{"x", "x", "x", "x", "x"}}
	srv := httptest.NewServer(stub.handler())
	defer srv.Close()
	p, err := New(config.LLM{Provider: "ollama", Host: srv.URL, ContextSize: 16384, AnalysisTimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	sent := func(p Provider, opts ChatOptions) any {
		t.Helper()
		if _, err := p.Chat(context.Background(), "m", []Message{{Role: "user", Text: "hi"}}, opts); err != nil {
			t.Fatal(err)
		}
		return stub.chats[len(stub.chats)-1]["options"].(map[string]any)["num_ctx"]
	}
	if n := sent(p, ChatOptions{}); n != 16384.0 {
		t.Errorf("configured: %v", n)
	}
	if n := sent(p.WithTemperature(1), ChatOptions{}); n != 16384.0 {
		t.Errorf("copy with another temperature: %v", n)
	}
	if n := sent(p, ChatOptions{Options: map[string]any{"num_ctx": 8192}}); n != 8192.0 {
		t.Errorf("a benchmark option wins: %v", n)
	}
	p.(*Ollama).SetContextSize(0)
	if n := sent(p, ChatOptions{}); n != nil {
		t.Errorf("0 leaves it to the server: %v", n)
	}
	think := true
	sent(p, ChatOptions{Think: &think})
	if stub.chats[4]["think"] != true {
		t.Error("thinking can be turned on")
	}
}

func TestOllamaEnforcesTheSchemaOnlyAfterARejectedAnswer(t *testing.T) {
	stub := &ollamaStub{replies: []string{"no JSON", goodReceipt}}
	srv := httptest.NewServer(stub.handler())
	defer srv.Close()
	p := NewOllama(srv.URL, 0, 5*time.Second)
	a, err := Analyse(context.Background(), p, "vis:1", testImages("a.png"), nil, PromptOptions{}, ChatOptions{})
	if err != nil || a.Attempts != 2 {
		t.Fatalf("%+v %v", a, err)
	}
	if f := stub.chats[0]["format"]; f != nil {
		t.Errorf("the first answer must be able to say unreadable freely: %v", f)
	}
	format, _ := stub.chats[1]["format"].(map[string]any)
	if alternatives, _ := format["anyOf"].([]any); len(alternatives) != 1 || format["$defs"] == nil {
		t.Errorf("the retry must ask for a receipt: %v", format)
	}
}
