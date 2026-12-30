package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tendstead/vision-bill/internal/config"
	"github.com/tendstead/vision-bill/internal/store"
)

func TestSavedLLMConnection(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	session := func(username string, admin bool) *http.Cookie {
		t.Helper()
		var id string
		err := e.st.Pool.QueryRow(ctx, `INSERT INTO users (username, hashed_password, is_admin)
			VALUES ($1, 'unused', $2) RETURNING id::text`, username, admin).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: "vb_session", Value: mintToken(id)}
	}
	admin, user := session("catalog-admin", true), session("catalog-user", false)
	const key = "synthetic-effective-key"
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		wantAuth := ""
		switch r.URL.Path {
		case "/trusted/v1/models":
			wantAuth = "Bearer " + key
		case "/changed/v1/models":
		default:
			t.Error("unexpected request path at startup origin")
		}
		if r.Method != http.MethodGet || r.ContentLength != 0 || r.Header.Get("Authorization") != wantAuth {
			t.Error("unexpected request at startup origin")
		}
		if r.URL.Path == "/changed/v1/models" {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, key)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"model/exact:alias"}]}`)
	}))
	defer upstream.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/trusted/v1/models" ||
			r.ContentLength != 0 || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request at newly saved origin")
		}
		fmt.Fprintf(w, `{"data":[{"id":"model/exact:alias"},{"id":%q}]}`, key)
	}))
	defer other.Close()

	path := filepath.Join(t.TempDir(), "config.yaml")
	sources := config.Sources{YAMLPath: path, EnvNames: func() []string { return []string{"LLM__API_KEY"} }, Env: func(name string) string {
		if name == "LLM__API_KEY" {
			return key
		}
		return ""
	}}
	configured := e.cfg.Get()
	configured.LLM.Provider = "openai"
	configured.LLM.Host = upstream.URL + "/trusted/v1"
	configured.LLM.APIKey = "synthetic-yaml-key"
	if err := config.Write(path, &configured); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(sources)
	if err != nil {
		t.Fatal(err)
	}
	e.cfg = config.NewHolder(saved)
	var applications int
	e.h = New(Options{
		Config: e.cfg, ConfigSources: sources, Provider: e.provider,
		Store:             func() *store.Store { return e.st },
		OnSettingsChanged: func(config.Config) { applications++ },
	})

	readSaved := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	const route = "/api/v1/system/settings/llm/test"
	if r := e.do("POST", route, nil); r.Code != 401 {
		t.Fatalf("anonymous status %d", r.Code)
	}
	if r := e.do("POST", route, nil, user); r.Code != 403 {
		t.Fatalf("non-admin status %d", r.Code)
	}
	if requests.Load() != 0 {
		t.Fatal("an unauthorized request called the endpoint")
	}
	before := readSaved()
	draftHost := other.URL + "/trusted/v1"
	draft := e.do("POST", route, map[string]string{"provider": "openai", "host": draftHost}, admin)
	if draft.Code != 200 || draft.json(t)["authentication"] != "restart_required" ||
		draft.json(t)["outcome"] != "listed" || !strings.Contains(draft.Body.String(), "model/exact:alias") ||
		strings.Contains(draft.Body.String(), key) || requests.Load() != 1 {
		t.Fatalf("unexpected draft connection result: HTTP %d %s", draft.Code, draft.Body)
	}
	if e.cfg.Get().LLM.Host != saved.LLM.Host || applications != 0 || !bytes.Equal(before, readSaved()) {
		t.Fatal("draft connection test modified or applied settings")
	}

	for i, tc := range []struct {
		name, host, outcome, auth string
	}{
		{"startup destination", configured.LLM.Host, "listed", "accepted"},
		{"different origin", other.URL + "/trusted/v1", "listed", "restart_required"},
		{"different path", upstream.URL + "/changed/v1", "credentials_required", "restart_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if i != 0 {
				update := settingsView{
					LLM:               llmSettingsView{saved.LLM.Provider, tc.host, saved.LLM.ModelName, saved.LLM.Temperature, saved.LLM.ContextSize},
					AllowRegistration: saved.Auth.AllowRegistration,
				}
				r := e.do(http.MethodPut, "/api/v1/system/settings", update, admin)
				if r.Code != 200 || !e.cfg.RestartRequired() {
					t.Fatalf("saving endpoint: HTTP %d %s", r.Code, r.Body)
				}
			}
			before := readSaved()
			r := e.do("POST", route, nil, admin)
			if r.Code != 200 {
				t.Fatalf("saved connection: HTTP %d", r.Code)
			}
			result := r.json(t)
			if result["reached"] != true || result["outcome"] != tc.outcome || result["authentication"] != tc.auth ||
				strings.Contains(r.Body.String(), key) || requests.Load() != int32(i+2) {
				t.Fatal("unexpected saved connection result")
			}
			if tc.outcome == "listed" && !strings.Contains(r.Body.String(), "model/exact:alias") {
				t.Fatal("exact ID missing from the catalog")
			}
			if e.cfg.Get().LLM.ModelName != saved.LLM.ModelName || applications != i || !bytes.Equal(before, readSaved()) {
				t.Fatal("connection test modified or applied settings")
			}
		})
	}
	e.provider.mu.Lock()
	defer e.provider.mu.Unlock()
	if e.provider.chatCalls != 0 {
		t.Fatal("connection test called the analysis provider")
	}
}
