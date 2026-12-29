package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// ContextSizer is implemented by providers that can tell the context window of
// a model without loading it.
type ContextSizer interface {
	// ContextSize returns the window in tokens, or 0 when it is unknown.
	ContextSize(ctx context.Context, model string) int
}

var errCutOff = errors.New("The answer was cut off. The context window of the model may be too small for this receipt")

// ContextTooSmall reports whether an analysis error points to a context window
// that is too small. Servers word this differently.
func ContextTooSmall(msg string) bool {
	msg = strings.ToLower(msg)
	for _, hint := range []string{"exceed_context_size", "exceeds the available context size", "context length exceeded",
		"context_length_exceeded", "maximum context length", "context window"} {
		if strings.Contains(msg, hint) {
			return true
		}
	}
	return false
}

// ContextSize is the requested window, limited by what the model supports. It
// is unknown when Ollama chooses the window itself.
func (o *Ollama) ContextSize(ctx context.Context, model string) int {
	size := o.context()
	if size == 0 {
		return 0
	}
	var show struct {
		ModelInfo map[string]json.RawMessage `json:"model_info"`
	}
	if err := o.do(ctx, http.MethodPost, "/api/show", map[string]string{"model": model}, &show); err != nil {
		return size
	}
	for key, value := range show.ModelInfo {
		if limit := positiveInt(value); strings.HasSuffix(key, ".context_length") && limit > 0 {
			size = min(size, limit)
		}
	}
	return size
}

// ContextSize reads the window from the model catalog, where the server lists it.
func (o *OpenAI) ContextSize(ctx context.Context, model string) int {
	data, err := o.do(ctx, http.MethodGet, openAICatalogPath, nil)
	if err != nil {
		return 0
	}
	models, _ := parseCatalog(data, "openai", o.key)
	for _, m := range models {
		if m.ID == model {
			return m.ContextSize
		}
	}
	return 0
}

// contextSize understands llama.cpp (the loaded window, or the start arguments
// of a model that its router has not loaded) and vLLM.
func (e catalogEntry) contextSize() int {
	if n := positiveInt(e.Meta.ContextSize); n > 0 {
		return n
	}
	if n := positiveInt(e.MaxModelLen); n > 0 {
		return n
	}
	var status struct {
		Args []string `json:"args"`
	}
	if json.Unmarshal(e.Status, &status) != nil {
		return 0
	}
	for i, arg := range status.Args {
		if arg == "--ctx-size" && i+1 < len(status.Args) {
			return positiveInt([]byte(status.Args[i+1]))
		}
	}
	return 0
}

func positiveInt(raw []byte) int {
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 0 {
		return 0
	}
	return n
}
