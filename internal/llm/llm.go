// Package llm contains the model-provider adapters (Ollama and
// OpenAI-compatible), the shared prompt and the extraction/repair loop.
// Receipt data is only ever sent to the endpoint the operator configured.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/tendstead/vision-bill/internal/domain"
)

// RetryLimit is the number of attempts including the first.
const RetryLimit = 3

// ModelInfo describes a vision-capable model.
type ModelInfo struct {
	ID            string   `json:"id"`
	ParameterSize *string  `json:"parameter_size"`
	Digest        *string  `json:"digest"`
	Capabilities  []string `json:"capabilities"`
}

// Analysis is a validated extraction with telemetry.
type Analysis struct {
	Receipt     *domain.Receipt
	Focused     *FocusedReceipt
	Attempts    int
	ElapsedMS   float64
	ModelDigest *string
}

// UnreadableError means the model cannot read the receipt reliably.
type UnreadableError struct{ Message string }

func (e *UnreadableError) Error() string { return e.Message }

// TimeoutError means an extraction exceeded its deadline.
type TimeoutError struct{ Message string }

func (e *TimeoutError) Error() string { return e.Message }

// NewTimeoutError returns the standard timeout error.
func NewTimeoutError() *TimeoutError {
	return &TimeoutError{"The LLM request timed out. Please try again."}
}

// ValidationFailure is a model reply that did not match the schema (retryable).
type ValidationFailure struct{ Detail string }

func (e *ValidationFailure) Error() string { return "LLM output failed validation: " + e.Detail }

// Image is one input photo.
type Image struct {
	Name      string // file name (MIME fallback when MediaType is empty)
	MediaType string
	Data      []byte
}

// Message is a chat message; user messages may carry images.
type Message struct {
	Role   string
	Text   string
	Images []Image
}

// Provider is the model backend abstraction.
type Provider interface {
	Models(ctx context.Context) ([]ModelInfo, error)
	CheckConnection(ctx context.Context) bool
	// Chat sends messages and returns the reply text.
	Chat(ctx context.Context, model string, msgs []Message, opts ChatOptions) (string, error)
	SetTemperature(t float64)
	// Temperature is the temperature currently in use.
	Temperature() float64
	// WithTemperature returns an independent copy using temperature t; the
	// live provider is never mutated by experiments.
	WithTemperature(t float64) Provider
	// SupportsThinking reports whether the "think" request option is honoured.
	SupportsThinking() bool
	// Kind names the provider implementation ("OllamaProvider", "OpenAIProvider").
	Kind() string
	// EndpointFingerprint identifies the configured endpoint without exposing it.
	EndpointFingerprint() string
	// Timeout is the complete extraction deadline.
	Timeout() time.Duration
	// Host is the configured host string.
	Host() string
}

// ChatOptions are per-request options (experiments).
type ChatOptions struct {
	Think *bool
	// Options are whitelisted per-request provider options (see
	// SanitizeProviderOptions); the provider maps them onto its request.
	Options map[string]any
	// Schema, when set, is a JSON schema the backend should enforce on the reply.
	Schema map[string]any
	// Trace, when set, receives request telemetry after every chat call.
	Trace func(map[string]any)
	// Step, when set, receives every processing step of Analyse as it happens.
	Step func(name string, data any)
}

func (o ChatOptions) snapshot(name string, r *domain.Receipt) {
	if o.Step != nil {
		o.Step(name, domain.SnapshotReceipt(r))
	}
}

var providePattern = regexp.MustCompile(`(?is)provide.*image`)

// Analyse runs the extraction on the ordered photos with up to RetryLimit
// self-correcting attempts.
func Analyse(ctx context.Context, p Provider, model string, images []Image, tags []string, popts PromptOptions, copts ChatOptions) (*Analysis, error) {
	started := time.Now()
	prompt := BuildPrompt(tags, len(images), popts)
	if !popts.NumbersOnly && !popts.ExtractionOnly {
		copts.Schema = replySchema(len(images) > 1)
	}
	// Models on Ollama call readable photos unreadable when the enforced schema
	// offers that as an alternative, and invent a receipt when it does not. The
	// first answer is therefore free; see the retry below.
	schema, freeFirst := copts.Schema, p.Kind() == "OllamaProvider"
	if freeFirst {
		copts.Schema = nil
	}
	msgs := []Message{{Role: "user", Text: prompt, Images: images}}

	// Both provider APIs report "length" for an answer that was cut off.
	cutOff, trace := false, copts.Trace
	copts.Trace = func(t map[string]any) {
		cutOff = t["finish_reason"] == "length"
		if trace != nil {
			trace(t)
		}
	}

	var last error
	for attempt := 1; attempt <= RetryLimit; attempt++ {
		content, err := chat(ctx, p, model, msgs, copts, attempt)
		if err != nil {
			return nil, err
		}
		if content == "" {
			last = errors.New("Empty response from model")
			if cutOff {
				last = errCutOff
			}
			continue
		}
		trimmed := strings.TrimLeft(content, " \t\r\n")
		if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "```") && providePattern.MatchString(content) {
			return nil, fmt.Errorf("Model '%s' returned a message indicating it cannot process images. "+
				"Please ensure the model supports vision capabilities.", model)
		}
		result := &Analysis{}
		var perr error
		if popts.NumbersOnly {
			result.Focused, perr = parseFocusedResponse(content)
		} else {
			result.Receipt, perr = parseResponse(content, len(images), copts)
		}
		if perr == nil {
			result.Attempts = attempt
			result.ElapsedMS = float64(time.Since(started).Microseconds()) / 1000
			return result, nil
		}
		var unreadable *UnreadableError
		if errors.As(perr, &unreadable) {
			return nil, perr
		}
		last = perr
		if cutOff {
			last = errCutOff
		}
		if copts.Step != nil {
			copts.Step("rejected", map[string]any{"attempt": attempt, "error": perr.Error()})
		}
		if freeFirst && schema != nil {
			copts.Schema = receiptOnly(schema)
		}
		// The rejected reply is not sent back: with long receipts it alone can
		// overflow the context window.
		msgs = []Message{{Role: "user", Text: prompt + "\nA previous answer was rejected because it was not valid JSON matching the required " +
			"schema. Error: " + truncateRunes(perr.Error(), 1000) + "\nAvoid this error and respond with ONLY the JSON.", Images: images}}
	}
	return nil, fmt.Errorf("Failed to get a valid response from model '%s' after %d attempts: %w", model, RetryLimit, last)
}

// chat sends one attempt and records the request and the unchanged reply.
func chat(ctx context.Context, p Provider, model string, msgs []Message, copts ChatOptions, attempt int) (string, error) {
	if copts.Step == nil {
		return p.Chat(ctx, model, msgs, copts)
	}
	photos := []map[string]any{}
	for _, img := range msgs[0].Images {
		photos = append(photos, map[string]any{"media_type": img.MediaType, "size_bytes": len(img.Data)})
	}
	copts.Step("request", map[string]any{"attempt": attempt, "provider": p.Kind(), "model": model,
		"temperature": p.Temperature(), "photos": photos, "prompt": msgs[0].Text})
	telemetry, trace := map[string]any{}, copts.Trace
	copts.Trace = func(t map[string]any) {
		telemetry = t
		if trace != nil {
			trace(t)
		}
	}
	content, err := p.Chat(ctx, model, msgs, copts)
	if err == nil {
		copts.Step("reply", map[string]any{"attempt": attempt, "telemetry": telemetry, "text": content})
	}
	return content, err
}

// ParseResponse validates a model reply (JSON, optionally fenced) into a Receipt.
func ParseResponse(response string, imageCount int) (*domain.Receipt, error) {
	return parseResponse(response, imageCount, ChatOptions{})
}

func parseResponse(response string, imageCount int, copts ChatOptions) (*domain.Receipt, error) {
	raw := replyJSON(response)
	if msg, ok := unreadableMessage(raw); ok {
		return nil, &UnreadableError{Message: truncateRunes(msg, 1000)}
	}
	if imageCount > 1 {
		r, issues := domain.ParseReceipt([]byte(raw), domain.Options{MultiImage: true, Extraction: true})
		if issues != nil {
			return nil, &ValidationFailure{Detail: issues.Error()}
		}
		copts.snapshot("parsed", r)
		out, err := Reconcile(r, imageCount)
		if err != nil {
			return nil, err
		}
		copts.snapshot("reconciled", out)
		out = settle(out)
		copts.snapshot("settled", out)
		return out, nil
	}
	r, issues := domain.ParseReceipt([]byte(raw), domain.Options{Extraction: true})
	if issues != nil {
		return nil, &ValidationFailure{Detail: issues.Error()}
	}
	copts.snapshot("parsed", r)
	r = settle(r)
	copts.snapshot("settled", r)
	return r, nil
}

// settle derives what follows exactly from the printed rows and attaches
// deposits to their items. When the rows add up to the total, prices include
// tax and every discount is already a row: subtotal is then the total without
// tax. Models often return the gross sum or a savings hint there.
func settle(r *domain.Receipt) *domain.Receipt {
	rows, taxes := decimal.Zero, decimal.Zero
	for _, item := range r.LineItems {
		rows = rows.Add(item.TotalPrice)
	}
	for _, tax := range r.Taxes {
		taxes = taxes.Add(tax.Amount)
	}
	noTip := r.Tip == nil || r.Tip.IsZero()
	if len(r.LineItems) > 0 && noTip && rows.Equal(r.Total) {
		r.DiscountTotal = decimal.Zero
		if taxes.IsPositive() && taxes.Equal(r.TaxTotal) {
			r.Subtotal = r.Total.Sub(r.TaxTotal)
		}
	}
	r.LineItems = domain.AttachDeposits(r.LineItems)
	return r
}

func replyJSON(response string) string {
	raw := strings.TrimSpace(response)
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(raw, "```json"), "```"))
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Reconcile removes verified overlap rows from a multi-photo extraction.
// Errors are plain (retryable) validation failures.
func Reconcile(r *domain.Receipt, imageCount int) (*domain.Receipt, error) {
	items := r.LineItems
	sources := make([]int, len(items))
	for i, it := range items {
		sources[i] = *it.SourceImage
	}
	for i := range sources {
		if i > 0 && sources[i] < sources[i-1] || sources[i] >= imageCount {
			return nil, &ValidationFailure{"Line items must be grouped in input photo order with valid source_image"}
		}
	}
	type pair struct{ a, b int }
	groups := map[int][]pair{}
	for _, c := range r.DuplicateCandidates {
		a, b := c.First, c.Second
		// A wrong hint is ignored: rejecting it would discard a good extraction.
		if !(0 <= a && a < b && b < len(items)) || sources[b] != sources[a]+1 {
			continue
		}
		groups[sources[a]] = append(groups[sources[a]], pair{a, b})
	}
	removed := map[int]bool{}
	// Deterministic order of source groups.
	for source := 0; source < imageCount; source++ {
		pairs := groups[source]
		if len(pairs) == 0 {
			continue
		}
		sortPairs(pairs, func(x, y pair) bool { return x.a < y.a || x.a == y.a && x.b < y.b })
		var earlier, later []int
		for i, v := range sources {
			if v == source {
				earlier = append(earlier, i)
			}
			if v == source+1 {
				later = append(later, i)
			}
		}
		n := len(pairs)
		ok := n <= len(earlier) && n <= len(later)
		if ok {
			for k := 0; k < n; k++ {
				if pairs[k].a != earlier[len(earlier)-n+k] || pairs[k].b != later[k] {
					ok = false
				}
			}
		}
		if !ok {
			continue
		}
		all := true
		for _, p := range pairs {
			if !verifyDuplicate(items[p.a], items[p.b]) {
				all = false
			}
		}
		if all {
			for _, p := range pairs {
				removed[p.b] = true
			}
		}
	}
	out := *r
	out.DuplicateCandidates = nil
	out.LineItems = nil
	for i, it := range items {
		if !removed[i] {
			it.SourceImage = nil
			out.LineItems = append(out.LineItems, it)
		}
	}
	if out.LineItems == nil {
		out.LineItems = []domain.LineItem{}
	}
	return &out, nil
}

func sortPairs[T any](s []T, less func(a, b T) bool) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && less(s[j], s[j-1]); j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// verifyDuplicate demands equal normalised name, quantity and total.
func verifyDuplicate(a, b domain.LineItem) bool {
	norm := func(s string) string { return domain.NormalizeHistoryKey(s) }
	l, r := norm(a.Description), norm(b.Description)
	return l != "" && r != "" && l == r && a.Quantity.Equal(b.Quantity) && a.TotalPrice.Equal(b.TotalPrice)
}

// unreadableMessage extracts {"error": {"code": "unreadable", "message": str}}.
func unreadableMessage(raw string) (string, bool) {
	var doc struct {
		Error *struct {
			Code    any `json:"code"`
			Message any `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || doc.Error == nil {
		return "", false
	}
	code, _ := doc.Error.Code.(string)
	msg, ok := doc.Error.Message.(string)
	return msg, code == "unreadable" && ok
}
