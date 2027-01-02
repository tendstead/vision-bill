package httpapi

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/tendstead/vision-bill/internal/config"
	"github.com/tendstead/vision-bill/internal/llm"
)

type llmSettingsView struct {
	Provider    string  `json:"provider"`
	Host        string  `json:"host"`
	ModelName   string  `json:"model_name"`
	Temperature float64 `json:"temperature"`
	ContextSize int     `json:"context_size"`
}

type settingsView struct {
	LLM               llmSettingsView   `json:"llm"`
	AllowRegistration bool              `json:"allow_registration"`
	TestMode          bool              `json:"test_mode"`
	Sources           map[string]string `json:"sources"`
	RestartRequired   bool              `json:"restart_required"`
}

func (s *Server) systemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/photo-worker", s.admin(s.photoSettings))
	mux.HandleFunc("PUT /api/v1/system/photo-worker", s.admin(s.photoSettings))
	mux.HandleFunc("GET /api/v1/system/ui-config", s.uiConfig)
	mux.HandleFunc("GET /api/v1/system/model-context", s.authed(s.modelContext))
	mux.HandleFunc("GET /api/v1/system/reading-quality", s.admin(s.readingQuality))
	mux.HandleFunc("DELETE /api/v1/system/reading-quality", s.admin(s.resetReadingQuality))
	mux.HandleFunc("GET /api/v1/system/settings", s.admin(func(w http.ResponseWriter, _ *http.Request, _ userView) {
		writeJSON(w, http.StatusOK, s.settingsView())
	}))
	mux.HandleFunc("PUT /api/v1/system/settings", s.admin(s.updateSettings))
	mux.HandleFunc("POST /api/v1/system/settings/llm/test", s.admin(s.testLLMConnection))
}

func (s *Server) testLLMConnection(w http.ResponseWriter, r *http.Request, _ userView) {
	candidate := s.cfg().LLM
	if r.ContentLength != 0 {
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "Expected application/json")
			return
		}
		var body struct {
			Provider *string `json:"provider"`
			Host     *string `json:"host"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		var errs validationErrors
		if body.Provider == nil {
			errs.add(fieldError{Type: "missing", Loc: bodyLoc("provider"), Msg: "Field required"})
		}
		if body.Host == nil {
			errs.add(fieldError{Type: "missing", Loc: bodyLoc("host"), Msg: "Field required"})
		}
		if len(errs) > 0 {
			errs.write(w)
			return
		}
		candidate.Provider = *body.Provider
		candidate.Host = *body.Host
	}
	matchesStartup := s.opts.Config.LLMEndpointMatchesStartup(candidate)
	writeJSON(w, http.StatusOK, llm.TestCatalog(r.Context(), candidate, matchesStartup))
}

// uiConfig is public and available even while the database is down.
func (s *Server) uiConfig(w http.ResponseWriter, _ *http.Request) {
	c := s.cfg()
	worker := s.opts.Photos.Status()
	out := map[string]bool{
		"bypass_review_default": c.Images.BypassReviewDefault,
		"registration_open":     c.Auth.AllowRegistration,
		"photo_worker":          worker.Enabled,
		"photo_worker_paused":   worker.Mode != "disabled" && !worker.Enabled,
	}
	if s.opts.Files != nil {
		out["heic_supported"] = s.opts.Files.HEICSupported()
	}
	writeJSON(w, http.StatusOK, out)
}

// modelContext tells the context window of the configured model, or null when
// the model server does not reveal it.
func (s *Server) modelContext(w http.ResponseWriter, r *http.Request, _ userView) {
	var out struct {
		ContextSize *int `json:"context_size"`
	}
	if p, ok := s.opts.Provider.(llm.ContextSizer); ok && !s.opts.Config.RestartRequired() {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if n := p.ContextSize(ctx, s.cfg().LLM.ModelName); n > 0 {
			out.ContextSize = &n
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// readingQuality tells an admin whether recent receipts needed many
// corrections. It reveals counts only, not whose receipts these are.
func (s *Server) readingQuality(w http.ResponseWriter, r *http.Request, _ userView) {
	q, err := s.db().ReadingQuality(r.Context(), s.cfg().LLM.ModelName)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (s *Server) resetReadingQuality(w http.ResponseWriter, r *http.Request, _ userView) {
	if err := s.db().ResetReadingQuality(r.Context()); err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) settingsView() settingsView {
	c := s.cfg()
	return settingsView{
		LLM:               llmSettingsView{c.LLM.Provider, c.LLM.Host, c.LLM.ModelName, c.LLM.Temperature, c.LLM.ContextSize},
		AllowRegistration: c.Auth.AllowRegistration,
		TestMode:          c.LLM.TestMode,
		Sources:           config.EditableSources(s.opts.ConfigSources),
		RestartRequired:   s.opts.Config.RestartRequired(),
	}
}

type settingsUpdate struct {
	LLM *struct {
		Provider    *string  `json:"provider"`
		Host        *string  `json:"host"`
		ModelName   *string  `json:"model_name"`
		Temperature *float64 `json:"temperature"`
		// ContextSize stays unchanged when omitted.
		ContextSize *int `json:"context_size"`
	} `json:"llm"`
	AllowRegistration *bool `json:"allow_registration"`
	// TestMode stays unchanged when omitted.
	TestMode *bool `json:"test_mode"`
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request, _ userView) {
	var body settingsUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	var errs validationErrors
	if body.LLM == nil {
		errs.add(fieldError{Type: "missing", Loc: bodyLoc("llm"), Msg: "Field required"})
	} else {
		l := body.LLM
		if l.Provider == nil {
			errs.add(fieldError{Type: "missing", Loc: []any{"body", "llm", "provider"}, Msg: "Field required"})
		} else if p := *l.Provider; p != "ollama" && p != "anthropic" && p != "openai" {
			errs.add(fieldError{Type: "enum", Loc: []any{"body", "llm", "provider"},
				Msg: "Input should be 'ollama', 'anthropic' or 'openai'", Input: p,
				Ctx: map[string]any{"expected": "'ollama', 'anthropic' or 'openai'"}})
		}
		for _, f := range []struct {
			name string
			v    *string
		}{{"host", l.Host}, {"model_name", l.ModelName}} {
			if f.v == nil {
				errs.add(fieldError{Type: "missing", Loc: []any{"body", "llm", f.name}, Msg: "Field required"})
			} else if *f.v == "" {
				errs.add(fieldError{Type: "string_too_short", Loc: []any{"body", "llm", f.name},
					Msg: "String should have at least 1 character", Input: "", Ctx: map[string]any{"min_length": 1}})
			}
		}
		if l.Temperature == nil {
			errs.add(fieldError{Type: "missing", Loc: []any{"body", "llm", "temperature"}, Msg: "Field required"})
		} else if *l.Temperature < 0 {
			errs.add(fieldError{Type: "greater_than_equal", Loc: []any{"body", "llm", "temperature"},
				Msg: "Input should be greater than or equal to 0", Input: *l.Temperature, Ctx: map[string]any{"ge": 0}})
		} else if *l.Temperature > 2 {
			errs.add(fieldError{Type: "less_than_equal", Loc: []any{"body", "llm", "temperature"},
				Msg: "Input should be less than or equal to 2", Input: *l.Temperature, Ctx: map[string]any{"le": 2}})
		}
		if n := l.ContextSize; n != nil && *n < 0 {
			errs.add(fieldError{Type: "greater_than_equal", Loc: []any{"body", "llm", "context_size"},
				Msg: "Input should be greater than or equal to 0", Input: *n, Ctx: map[string]any{"ge": 0}})
		} else if n != nil && *n > config.MaxContextSize {
			errs.add(fieldError{Type: "less_than_equal", Loc: []any{"body", "llm", "context_size"},
				Msg: fmt.Sprintf("Input should be less than or equal to %d", config.MaxContextSize), Input: *n, Ctx: map[string]any{"le": config.MaxContextSize}})
		}
	}
	if body.AllowRegistration == nil {
		errs.add(fieldError{Type: "missing", Loc: bodyLoc("allow_registration"), Msg: "Field required"})
	}
	if len(errs) > 0 {
		errs.write(w)
		return
	}

	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	sources := config.EditableSources(s.opts.ConfigSources)
	cur := s.cfg()
	type change struct {
		field   string
		changed bool
	}
	var locked []string
	for _, c := range []change{
		{"llm.provider", *body.LLM.Provider != cur.LLM.Provider},
		{"llm.host", *body.LLM.Host != cur.LLM.Host},
		{"llm.model_name", *body.LLM.ModelName != cur.LLM.ModelName},
		{"llm.temperature", *body.LLM.Temperature != cur.LLM.Temperature},
		{"llm.context_size", body.LLM.ContextSize != nil && *body.LLM.ContextSize != cur.LLM.ContextSize},
		{"llm.test_mode", body.TestMode != nil && *body.TestMode != cur.LLM.TestMode},
		{"auth.allow_registration", *body.AllowRegistration != cur.Auth.AllowRegistration},
	} {
		if c.changed && sources[c.field] == "environment" {
			locked = append(locked, c.field)
		}
	}
	if len(locked) > 0 {
		writeError(w, http.StatusConflict, "These settings are controlled by environment variables: "+strings.Join(locked, ", "))
		return
	}

	apply := func(c *config.Config) error {
		c.LLM.Provider = *body.LLM.Provider
		c.LLM.Host = *body.LLM.Host
		c.LLM.ModelName = *body.LLM.ModelName
		c.LLM.Temperature = *body.LLM.Temperature
		if body.LLM.ContextSize != nil {
			c.LLM.ContextSize = *body.LLM.ContextSize
		}
		c.Auth.AllowRegistration = *body.AllowRegistration
		if body.TestMode != nil {
			c.LLM.TestMode = *body.TestMode
		}
		return nil
	}
	candidate := cur
	_ = apply(&candidate)
	if err := config.Write(s.opts.ConfigSources.YAMLPath, &candidate); err != nil {
		s.opts.Logger.Error("write config", "err", err)
		writeError(w, http.StatusServiceUnavailable, "Could not write application config")
		return
	}
	_ = s.opts.Config.Update(apply)
	before, after := cur.LLM, candidate.LLM
	before.TestMode = after.TestMode
	if before != after {
		// Receipts read with the old settings say nothing about the new ones.
		if err := s.db().ResetReadingQuality(r.Context()); err != nil {
			s.opts.Logger.Error("reset reading quality", "err", err)
		}
	}
	if s.opts.OnSettingsChanged != nil {
		s.opts.OnSettingsChanged(s.cfg())
	}
	writeJSON(w, http.StatusOK, s.settingsView())
}
