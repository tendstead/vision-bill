package httpapi

import "testing"

func TestAnalysisStats(t *testing.T) {
	e := newEnv(t, true)
	admin, alice := e.user(t, "root", true), e.user(t, "alice", false)
	const route = "/api/v1/system/analysis-stats"
	if r := e.do("GET", route, nil, alice.cookie); r.Code != 403 {
		t.Fatalf("non-admin: %d", r.Code)
	}
	e.provider.set(false, modelReceipt)
	if r := e.upload(t, alice, "", pngData); r.Code/100 != 2 {
		t.Fatalf("upload: %d %s", r.Code, r.Body)
	}
	for range 2 {
		r := e.do("GET", route, nil, admin.cookie)
		got := r.json(t)
		if r.Code != 200 || len(got) != 9 || got["attempts"] != float64(1) || got["analyzed"] != float64(1) || got["median_ms"] == nil {
			t.Fatalf("unexpected summary: %s", r.Body)
		}
	}

	e.provider.mu.Lock()
	calls := e.provider.chatCalls
	e.provider.mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected one inference, got %d", calls)
	}
	// A missing optional table must not turn a successful extraction into a retry.
	if _, err := e.st.Pool.Exec(t.Context(), "DROP TABLE analysis_samples"); err != nil {
		t.Fatal(err)
	}
	e.provider.set(false, modelReceipt)
	if r := e.upload(t, alice, "", pngData); r.Code/100 != 2 {
		t.Fatalf("upload without statistics: %d %s", r.Code, r.Body)
	}
}
