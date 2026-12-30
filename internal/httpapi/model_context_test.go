package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/tendstead/vision-bill/internal/llm"
)

type sizedProvider struct {
	*fakeProvider
	size int
}

func (p *sizedProvider) ContextSize(context.Context, string) int { return p.size }

func TestModelContext(t *testing.T) {
	e := newEnv(t, true)
	const route = "/api/v1/system/model-context"
	if r := e.do("GET", route, nil); r.Code != 401 {
		t.Fatalf("anonymous: %d", r.Code)
	}
	alice := e.user(t, "alice", false)
	get := func(p llm.Provider) any {
		t.Helper()
		s := &Server{opts: Options{Config: e.cfg, Provider: p}}
		rec := httptest.NewRecorder()
		s.modelContext(rec, httptest.NewRequest("GET", route, nil), userView{})
		return resp{rec}.json(t)["context_size"]
	}
	if r := e.do("GET", route, nil, alice.cookie); r.Code != 200 || r.json(t)["context_size"] != nil {
		t.Fatalf("unknown size: %d %s", r.Code, r.Body)
	}
	if n := get(&sizedProvider{e.provider, 8192}); n != 8192.0 {
		t.Errorf("known size: %v", n)
	}
}

func TestContextTooSmallIsExplained(t *testing.T) {
	e := newEnv(t, true)
	alice := e.user(t, "alice", false)
	e.provider.set(false)
	e.provider.chatErr = &llm.StatusError{Code: 400, Body: "request (4469 tokens) exceeds the available context size (4096 tokens)"}
	r := e.upload(t, alice, "", pngData)
	if r.Code != 502 || r.json(t)["status"] != "failed" {
		t.Fatalf("upload: %d %s", r.Code, r.Body)
	}
	id := r.json(t)["image_id"].(string)
	if img := e.do("GET", "/api/v1/images/"+id, nil, alice.cookie).json(t); img["context_too_small"] != true || img["id"] != id {
		t.Errorf("image: %v", img)
	}
}
