package httpapi

import (
	"context"
	"strings"
	"testing"
)

const readingRoute = "/api/v1/system/reading-quality"

func TestReadingQualityHint(t *testing.T) {
	e := newEnv(t, true)
	admin, alice := e.user(t, "root", true), e.user(t, "alice", false)
	for _, method := range []string{"GET", "DELETE"} {
		if r := e.do(method, readingRoute, nil, alice.cookie); r.Code != 403 {
			t.Fatalf("%s as a user: %d", method, r.Code)
		}
	}
	expect := func(when string, hint bool, receipts, corrected float64) {
		t.Helper()
		r := e.do("GET", readingRoute, nil, admin.cookie)
		got := r.json(t)
		if r.Code != 200 || got["hint"] != hint || got["receipts"] != receipts || got["corrected"] != corrected {
			t.Errorf("%s: %d %s", when, r.Code, r.Body)
		}
	}
	read := func(query string) string {
		t.Helper()
		e.provider.set(false, modelReceipt)
		if r := e.upload(t, alice, query, pngData); r.Code/100 != 2 {
			t.Fatalf("upload: %d %s", r.Code, r.Body)
		}
		var id string
		if err := e.st.Pool.QueryRow(context.Background(), "SELECT id::text FROM receipts ORDER BY created_at DESC LIMIT 1").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	save := func(id, body string) {
		t.Helper()
		if r := e.do("PUT", "/api/v1/receipts/"+id, body, alice.cookie); r.Code != 200 {
			t.Fatalf("save: %d %s", r.Code, r.Body)
		}
	}
	corrected := strings.NewReplacer(`"unit_price": "1.00", "total_price": "1.00"`, `"unit_price": "7.00", "total_price": "7.00"`,
		`"total": "1.00"}`, `"total": "7.00"}`).Replace(modelReceipt)
	renamed := strings.NewReplacer(`"Milk"`, `"Oat milk"`, `"grocery"`, `"other"`).Replace(modelReceipt)

	first := read("")
	read("?bypass_review=true")
	expect("nothing reviewed", false, 0, 0)
	save(first, corrected)
	expect("one corrected", false, 1, 1)
	save(first, corrected)
	expect("saved again", false, 1, 1)
	save(read(""), renamed)
	expect("other name and category", false, 2, 1)
	second := read("")
	save(second, corrected)
	expect("two corrected", true, 3, 2)

	settings := func(testMode bool, contextSize int) {
		t.Helper()
		l := e.cfg.Get().LLM
		r := e.do("PUT", "/api/v1/system/settings", map[string]any{"allow_registration": true, "test_mode": testMode,
			"llm": map[string]any{"provider": l.Provider, "host": l.Host, "model_name": l.ModelName, "temperature": l.Temperature, "context_size": contextSize}}, admin.cookie)
		if r.Code != 200 {
			t.Fatalf("settings: %d %s", r.Code, r.Body)
		}
	}
	size := e.cfg.Get().LLM.ContextSize
	settings(true, size)
	expect("test mode only", true, 3, 2)
	settings(true, size+1024)
	expect("other model settings", false, 0, 0)

	save(read(""), corrected)
	save(read(""), corrected)
	expect("again", true, 2, 2)
	if r := e.do("DELETE", readingRoute, nil, admin.cookie); r.Code != 204 {
		t.Fatalf("dismiss: %d", r.Code)
	}
	expect("dismissed", false, 0, 0)
	save(second, modelReceipt)
	expect("old receipt saved later", false, 0, 0)
}
