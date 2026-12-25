package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tendstead/vision-bill/internal/config"
)

const (
	catalogTimeout    = 5 * time.Second
	maxCatalogBytes   = 2 << 20
	ollamaCatalogPath = "/api/tags"
	openAICatalogPath = "/models"
)

type CatalogModel struct {
	ID         string `json:"id"`
	ImageInput string `json:"image_input"`
	// ContextSize is the context window in tokens, if the server lists it.
	ContextSize int `json:"context_size,omitempty"`
}

type CatalogResult struct {
	Reached        bool           `json:"reached"`
	Authentication string         `json:"authentication"`
	Outcome        string         `json:"outcome"`
	Models         []CatalogModel `json:"models"`
}

// TestCatalog makes a single read-only catalog request using the saved provider.
// It sends configured credentials only when matchesStartup is true.
func TestCatalog(ctx context.Context, saved config.LLM, matchesStartup bool) CatalogResult {
	result := CatalogResult{Authentication: "unknown", Outcome: "unsupported", Models: []CatalogModel{}}
	provider, err := New(saved)
	if err != nil {
		return result
	}
	host := saved.Host
	if saved.Provider == "ollama" && !strings.Contains(host, "://") {
		host = "http://" + host
	}
	var client *http.Client
	var endpoint, key string
	switch p := provider.(type) {
	case *Ollama:
		client, endpoint = p.client, p.base+ollamaCatalogPath
	case *OpenAI:
		client, endpoint, key = p.client, p.base+openAICatalogPath, p.key
	default:
		return result
	}
	sendKey := key != "" && matchesStartup
	if key != "" && !matchesStartup {
		result.Authentication = "restart_required"
	}
	if !validCatalogURL(host) || !validCatalogURL(endpoint) {
		result.Outcome = "invalid_endpoint"
		return result
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		result.Outcome = "invalid_endpoint"
		return result
	}
	req.Header.Set("Accept", "application/json")
	if sendKey {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	// Use the provider transport directly so redirects never trigger another request.
	resp, err := client.Transport.RoundTrip(req)
	if err != nil {
		result.Outcome = "unreachable"
		if IsTimeout(err) {
			result.Outcome = "timeout"
		}
		return result
	}
	defer resp.Body.Close()
	result.Reached = true
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		result.Outcome = "credentials_required"
		if sendKey {
			result.Authentication, result.Outcome = "rejected", "credentials"
		}
	case resp.StatusCode/100 == 3:
		result.Outcome = "redirect"
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented:
		result.Outcome = "unsupported"
	case resp.StatusCode/100 != 2:
		result.Outcome = "server_error"
	default:
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
		switch {
		case IsTimeout(err):
			result.Outcome = "timeout"
		case err != nil || len(body) > maxCatalogBytes:
			result.Outcome = "invalid_response"
		default:
			result.Models, result.Outcome = parseCatalog(body, saved.Provider, saved.APIKey)
			if sendKey && (result.Outcome == "listed" || result.Outcome == "empty") {
				result.Authentication = "accepted"
			}
		}
	}
	return result
}

func validCatalogURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && u.User == nil && !u.ForceQuery && u.RawQuery == "" &&
		!strings.Contains(raw, "#")
}

type catalogEntry struct {
	ID           string   `json:"id"`
	Model        string   `json:"model"`
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
	Architecture struct {
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
	Meta struct {
		Modalities  []string        `json:"modalities"`
		ContextSize json.RawMessage `json:"n_ctx"`
	} `json:"meta"`
	MaxModelLen json.RawMessage `json:"max_model_len"`
	Status      json.RawMessage `json:"status"`
}

func (e catalogEntry) imageInput(hybrid bool) string {
	if modes := e.Architecture.InputModalities; len(modes) > 0 {
		for _, mode := range modes {
			if mode == "image" {
				return "supported"
			}
		}
		return "unsupported"
	}
	for _, capability := range e.Capabilities {
		if capability == "vision" || (hybrid && capability == "multimodal") {
			return "supported"
		}
	}
	for _, mode := range e.Meta.Modalities {
		if mode == "image" {
			return "supported"
		}
	}
	return "unknown"
}

func parseCatalog(body []byte, provider, key string) ([]CatalogModel, string) {
	models := []CatalogModel{}
	var catalog struct {
		Models []catalogEntry `json:"models"`
		Data   []catalogEntry `json:"data"`
	}
	if err := json.Unmarshal(body, &catalog); err != nil {
		return models, "invalid_response"
	}
	if provider == "ollama" {
		catalog.Data = nil
	}
	if catalog.Models == nil && catalog.Data == nil {
		return models, "unsupported"
	}
	type modelPosition struct {
		index    int
		explicit bool
	}
	byID := make(map[string]modelPosition)
	hasID := false
	add := func(id string, entry catalogEntry, hybrid bool) {
		if strings.TrimSpace(id) == "" {
			return
		}
		hasID = true
		if key != "" && strings.Contains(id, key) {
			return
		}
		imageInput := entry.imageInput(hybrid)
		explicit := len(entry.Architecture.InputModalities) > 0
		if position, exists := byID[id]; exists {
			if explicit || (!position.explicit && imageInput != "unknown") {
				models[position.index].ImageInput = imageInput
				byID[id] = modelPosition{position.index, explicit}
			}
			if n := entry.contextSize(); n > 0 {
				models[position.index].ContextSize = n
			}
			return
		}
		byID[id] = modelPosition{len(models), explicit}
		models = append(models, CatalogModel{ID: id, ImageInput: imageInput, ContextSize: entry.contextSize()})
	}
	for _, entry := range catalog.Models {
		id := entry.Model
		if id == "" {
			id = entry.Name
		}
		add(id, entry, provider == "openai")
	}
	for _, entry := range catalog.Data {
		add(entry.ID, entry, false)
	}
	switch {
	case len(models) > 0:
		return models, "listed"
	case !hasID && len(catalog.Models)+len(catalog.Data) > 0:
		return models, "invalid_response"
	default:
		return models, "empty"
	}
}
