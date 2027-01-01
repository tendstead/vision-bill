package httpapi

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tendstead/vision-bill/internal/analysis"
	"github.com/tendstead/vision-bill/internal/llm"
	"github.com/tendstead/vision-bill/internal/store"
)

func TestHabitBudget(t *testing.T) {
	rows := []store.HabitRow{{Currency: "EUR", Kind: "total", Count: 2, Amount: "10.00"}}
	for range 100 {
		rows = append(rows, store.HabitRow{Currency: "EUR", Kind: "item", Label: strings.Repeat("ä", 40)})
	}
	for locale, language := range map[string]string{"de": "German", "en": "English", "": "English"} {
		msgs, reduced, n := habitMessages(rows, store.HabitFilter{Locale: locale, Weeks: 4, Mode: "habits"}, 2048)
		if !reduced || n != 2 || len(msgs) != 2 || !strings.Contains(msgs[0].Text, language) || len(msgs[1].Text) > 2048 || len(msgs[1].Images) != 0 {
			t.Fatal(msgs)
		}
		prompt := strings.ToLower(msgs[0].Text)
		if msgs[0].Role != "system" || !strings.Contains(prompt, "plain text") || !strings.Contains(prompt, "no markdown") || !strings.Contains(prompt, "yyyy-mm-dd") {
			t.Errorf("locale %q missing plain-text instructions in system message", locale)
		}
	}
	if msgs, _, _ := habitMessages(rows, store.HabitFilter{Weeks: 4, Mode: "habits"}, 128); len(msgs) != 0 {
		t.Fatal("over budget")
	}
}

func TestHabitValidation(t *testing.T) {
	s := Server{opts: Options{Now: time.Now}}
	for _, q := range []string{"weeks=53", "receipts=201", "weeks=0", "weeks=1&receipts=1", "locale=fr", "receipts=-1", "weeks=1.5"} {
		w := httptest.NewRecorder()
		s.analyseHabits(w, httptest.NewRequest("POST", "/?"+q, nil), userView{}, nil)
		if w.Code != 422 {
			t.Fatal(q, w.Code)
		}
	}
}

func TestHabitSelection(t *testing.T) {
	e := newEnv(t, true)
	a, b := e.user(t, "alice", true), e.user(t, "bob", false)
	const path = "/api/v1/statistics/habits?"
	post := func(q string) resp { return e.do("POST", path+q, nil, a.cookie) }
	today := time.Now().UTC()
	for i, u := range []bool{false, true, true, true} {
		owner := a
		if !u {
			owner = b
		}
		e.seed(t, owner, receiptJSON("Shop", today.AddDate(0, 0, -i*4).Format("2006-01-02"), "2", "1", "2", "2", "grocery", "credit_card", "null"), "verified")
		if !u && (post("").json(t)["count"] != float64(0) || e.provider.chatCalls != 0) {
			t.Fatal("foreign history")
		}
	}
	rows, err := e.st.HabitRows(t.Context(), a.id, today, store.HabitFilter{Receipts: 2})
	if err != nil {
		t.Fatal(err)
	}
	msgs, _, _ := habitMessages(rows, store.HabitFilter{Receipts: 2, Mode: "habits"}, 4096)
	data := msgs[1].Text
	if !strings.Contains(data, `"label":"whole milk","receipts":2,"amount":"4.00"`) || strings.Contains(data, "credit_card") || strings.Contains(data, "line_items") || strings.Contains(data, a.id) {
		t.Fatal(data)
	}
	e.provider.replies = []string{"one", "two"}
	for q, n := range map[string]int{"weeks=1&locale=de": 1, "receipts=2": 2} {
		if r := post(q); r.Code != 200 || r.json(t)["count"] != float64(n) {
			t.Fatal(r.Body)
		}
	}
}

type habitProvider struct {
	fakeProvider
	started chan []llm.Message
}

func (p *habitProvider) Chat(ctx context.Context, _ string, msgs []llm.Message, _ llm.ChatOptions) (string, error) {
	if p.started == nil {
		return "", errors.New("private upstream error")
	}
	p.started <- msgs
	<-ctx.Done()
	return "", ctx.Err()
}

func TestHabitRequestLifecycle(t *testing.T) {
	cfg, _ := testConfig(t)
	provider := &habitProvider{started: make(chan []llm.Message, 1)}
	s := Server{opts: Options{Config: cfg, Analysis: &analysis.Service{}, Provider: provider, Now: time.Now}}
	load := func(_ context.Context, id string, _ time.Time, f store.HabitFilter) ([]store.HabitRow, error) {
		if id != "owner" || f.Weeks != 0 || f.Receipts != 10 {
			t.Error("wrong selection")
		}
		return []store.HabitRow{{Currency: "EUR", Kind: "total", Count: 1, Amount: "2.00"}, {Currency: "USD", Kind: "total", Count: 2, Amount: "3.00"}, {Currency: "EUR", Kind: "item", Label: "Milk 12345678 test@example.com"}}, nil
	}
	run := func(ctx context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.analyseHabits(w, httptest.NewRequestWithContext(ctx, "POST", "/?receipts=10&locale=de", nil), userView{ID: "owner", CanSeeAll: true}, load)
		return w
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	select {
	case msgs := <-provider.started:
		if len(msgs) != 2 || len(msgs[1].Images) > 0 || !strings.Contains(msgs[0].Text, "German") {
			t.Fatal(msgs)
		}
		for _, bad := range []string{"12345678", "example.com", "payment", "line_items", "owner", "image_id"} {
			if strings.Contains(msgs[1].Text, bad) {
				t.Fatal(bad)
			}
		}
		for _, want := range []string{"EUR", "USD", "Milk"} {
			if !strings.Contains(msgs[1].Text, want) {
				t.Fatal(want)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("missing chat")
	}
	if run(t.Context()).Code != 409 {
		t.Fatal("duplicate")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancel failed")
	}
	provider.started = nil
	if w := run(t.Context()); w.Code != 502 || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w.Body)
	}
}

func TestHabitPricePrompt(t *testing.T) {
	h := &store.PriceHistory{Points: []store.PricePoint{{Date: "2026-03-01", Price: "1.7500", Store: "Mart 123456"}, {Date: "2026-03-02", Price: "2.0000", Store: "Shop"}}}
	rows := []store.HabitRow{{Kind: "total", Currency: "EUR", Count: 2}, {Kind: "unit_price_change", Label: "Tea", Currency: "EUR", History: h}}
	msgs, reduced, n := habitMessages(rows, store.HabitFilter{Mode: "prices", Weeks: 4}, 4096)
	if reduced || n != 2 || len(msgs) != 2 {
		t.Fatal(msgs)
	}
	data := msgs[1].Text
	if !strings.Contains(data, "2026-03-01") || !strings.Contains(data, "1.7500") || strings.Contains(data, "123456") || h.Points[0].Store != "Mart 123456" || !strings.Contains(msgs[0].Text, "gradual") {
		t.Fatal(msgs)
	}
}
