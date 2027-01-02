package httpapi

import (
	"testing"
	"time"
)

func TestHabitFilterRequests(t *testing.T) {
	e := newEnv(t, true)
	a := e.user(t, "reviewer", true)
	const path = "/api/v1/statistics/habits"
	today := time.Now().UTC().Format(time.DateOnly)
	e.seed(t, a, receiptJSON("Shop", today, "2", "1", "2", "2", "grocery", "credit_card", "null"), "verified")
	for _, body := range []string{
		`{"products":[]}`, `{"products":[{"description":"Coffee"}]}`, `{"group_products":true}`, `{"product_search":"coffee"}`,
		`{"mode":"bogus"}`, `{"weeks":0}`, `{"weeks":1,"months":2}`, `{"months":25}`,
		`{"date_from":"2026-02-29","date_to":"2026-03-01"}`, `{"date_to":"2026-01-02"}`,
		`{"date_from":"2026-02-01","date_to":"2026-01-31"}`, `{"merchants":[""]}`,
		`{"min_total":"3","max_total":"2.99"}`, `{"min_total":"1.001"}`, `{"max_total":-1}`,
		`{"collection_id":"bad"}`, `{"receipt_ids":["bad"]}`, `{"receipt_ids":[]}`, `{"store":"Shop"}`,
	} {
		if r := e.do("POST", path, body, a.cookie); r.Code != 422 {
			t.Errorf("%s returned %d", body, r.Code)
		}
	}
	body := map[string]any{"date_from": today, "date_to": today, "mode": "savings", "merchants": []string{"Shop"}, "product": "milk", "min_total": "2.00", "max_total": "2.00"}
	if r := e.do("POST", path+"/preview", body, a.cookie); r.Code != 200 || r.json(t)["count"] != float64(1) {
		t.Fatalf("preview %d %s", r.Code, r.Body)
	}
	if e.provider.chatCalls != 0 {
		t.Fatal("unexpected inference")
	}
	e.provider.replies = []string{"savings", "recurring"}
	for _, mode := range []string{"savings", "recurring"} {
		body["mode"] = mode
		if r := e.do("POST", path, body, a.cookie); r.Code != 200 || r.json(t)["count"] != float64(1) {
			t.Fatal(r.Body)
		}
	}
	body["merchants"] = []string{"Elsewhere"}
	if r := e.do("POST", path, body, a.cookie); r.Code != 200 || r.json(t)["count"] != float64(0) || e.provider.chatCalls != 2 {
		t.Fatal(r.Body)
	}
}

func TestHabitComparisonEvidence(t *testing.T) {
	e := newEnv(t, true)
	a := e.user(t, "reviewer", true)
	today := time.Now().UTC()
	for _, days := range []int{1, 20} {
		e.seed(t, a, receiptJSON("Shop", today.AddDate(0, 0, -days).Format(time.DateOnly), "2", "1", "2", "2", "grocery", "credit_card", "null"), "verified")
	}
	e.provider.replies = []string{"ok", "ok", "ok", "ok"}
	for mode, want := range map[string]int{"period": 3, "stores": 2, "frequency": 2, "unusual": 0} {
		r := e.do("POST", "/api/v1/statistics/habits", map[string]string{"mode": mode}, a.cookie)
		if r.Code != 200 || r.json(t)["count"] != float64(2) {
			t.Fatal(mode, r.Body)
		}
		facts, _ := r.json(t)["metrics"].([]any)
		if len(facts) != want {
			t.Error(mode, r.Body)
		}
	}
}
