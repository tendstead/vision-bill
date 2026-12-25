package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tendstead/vision-bill/internal/config"
)

func TestSavedCatalog(t *testing.T) {
	const key = "synthetic-catalog-key"
	for _, tc := range []struct {
		name, provider, body, outcome, auth string
		code                                int
		models                              []string
	}{
		{"ollama", "ollama", `{"models":[{"model":"exact:tag"}]}`, "listed", "unknown", 200, []string{"exact:tag=unknown"}},
		{"hybrid", "openai", `{"models":[{"name":"vision/alias","capabilities":["multimodal"]}],"data":[{"id":"vision/alias","meta":{"modalities":["text","image"]}},{"id":"text","architecture":{"input_modalities":["text"]}},{"id":"unreported","capabilities":["multimodal"]},{"id":"synthetic-catalog-key"}]}`, "listed", "accepted", 200, []string{"vision/alias=supported", "text=unsupported", "unreported=unknown"}},
		{"unauthorized", "openai", key, "credentials", "rejected", 401, nil},
		{"forbidden", "openai", key, "credentials", "rejected", 403, nil},
		{"empty", "openai", `{"data":[]}`, "empty", "accepted", 200, nil},
		{"missing array", "openai", `{"object":"list"}`, "unsupported", "unknown", 200, nil},
		{"missing endpoint", "openai", key, "unsupported", "unknown", 404, nil},
		{"malformed", "ollama", `{"models":[{}`, "invalid_response", "unknown", 200, nil},
		{"bad entries", "ollama", `{"models":[{}]}`, "invalid_response", "unknown", 200, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path, auth := "/api/tags", ""
				if tc.provider == "openai" {
					path, auth = "/v1/models", "Bearer "+key
				}
				if r.Method != http.MethodGet || r.URL.Path != path || r.Header.Get("Authorization") != auth || r.ContentLength != 0 {
					t.Errorf("unexpected catalog request")
				}
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			host := server.URL
			if tc.provider == "openai" {
				host += "/v1/"
			}
			got := TestCatalog(context.Background(), config.LLM{Provider: tc.provider, Host: host, APIKey: key}, true)
			if !got.Reached || got.Outcome != tc.outcome || got.Authentication != tc.auth {
				t.Fatalf("unexpected result %+v", got)
			}
			var models []string
			for _, m := range got.Models {
				models = append(models, m.ID+"="+m.ImageInput)
			}
			if strings.Join(models, ",") != strings.Join(tc.models, ",") {
				t.Fatalf("models %v, want %v", models, tc.models)
			}
		})
	}
}

func TestCatalogRedirectAndTimeout(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("catalog followed a redirect")
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	c := config.LLM{Provider: "openai", Host: source.URL, APIKey: "synthetic-key"}
	got := TestCatalog(context.Background(), c, true)
	source.Close()
	if !got.Reached || got.Outcome != "redirect" {
		t.Fatalf("redirect: %+v", got)
	}
	if got = TestCatalog(context.Background(), c, true); got.Reached || got.Outcome != "unreachable" {
		t.Fatalf("unreachable: %+v", got)
	}
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer stalled.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*catalogTimeout)
	defer cancel()
	c.Host = stalled.URL
	started := time.Now()
	if got = TestCatalog(ctx, c, true); !got.Reached || got.Outcome != "timeout" || time.Since(started) >= 2*catalogTimeout {
		t.Fatalf("timeout: %+v", got)
	}
}

func TestCatalogEndpointValidation(t *testing.T) {
	for _, host := range []string{
		"file:///tmp/config.yaml",
		"http://name:synthetic-secret@example.test",
		"http://example.test?token=synthetic-secret",
		"http://example.test#fragment",
		"http://[::1",
	} {
		result := TestCatalog(context.Background(), config.LLM{Provider: "ollama", Host: host}, true)
		if result.Outcome != "invalid_endpoint" || result.Reached {
			t.Errorf("unexpected result %+v", result)
		}
	}
	for _, host := range []string{"http://127.0.0.1:11434", "http://[::1]:11434", "https://host.docker.internal/proxy/v1"} {
		if !validCatalogURL(host) {
			t.Errorf("rejected self-hosted endpoint %q", host)
		}
	}
}

func TestCatalogCapabilityParsing(t *testing.T) {
	models, outcome := parseCatalog([]byte(`{
		"models":[{"model":"exact","capabilities":["multimodal"]},{"model":"text","capabilities":["multimodal"]}],
		"data":[{"id":"exact"},{"id":"text","architecture":{"input_modalities":["text"]}},{"id":"vision","architecture":{"input_modalities":["image"]}},
		{"id":"audio","architecture":{"input_modalities":["text","audio"]},"capabilities":["multimodal"]},
		{"id":"synthetic-secret"}]
	}`), "openai", "synthetic-secret")
	want := []CatalogModel{
		{ID: "exact", ImageInput: "supported"}, {ID: "text", ImageInput: "unsupported"},
		{ID: "vision", ImageInput: "supported"}, {ID: "audio", ImageInput: "unsupported"},
	}
	if outcome != "listed" || !slices.Equal(models, want) {
		t.Fatalf("outcome %s, models %+v", outcome, models)
	}
}
