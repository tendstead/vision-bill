package httpapi

import (
	"strings"
	"testing"
)

func TestBenchmarkScoredFieldsApplyToRunsAndReruns(t *testing.T) {
	e := newEnv(t, true)
	admin := e.user(t, "admin", true)
	e.verifiedReceiptWithPhoto(t, admin, pngData)
	e.provider.set(false, modelReceipt)
	const url = "/api/v1/benchmarks"
	scores := func(id string) map[string]any {
		t.Helper()
		e.drain(t)
		return e.do("GET", url+"/"+id+"/results", nil, admin.cookie).json2(t)[0]["scores"].(map[string]any)
	}
	scoring := func(run map[string]any) map[string]any {
		s, _ := run["experiment"].(map[string]any)["options"].(map[string]any)["scoring"].(map[string]any)
		return s
	}

	created := e.do("POST", url, `{"model_ids":["vis:1"],"experiment":{"scoring":{"ignore":["taxes.name","taxes.rate","taxes.amount"],"merge_card_payments":true}}}`, admin.cookie)
	if created.Code != 202 {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	parent := created.json(t)
	id := parent["id"].(string)
	if s := scoring(parent); len(s["ignore"].([]any)) != 3 || s["merge_card_payments"] != true {
		t.Fatalf("scoring: %v", s)
	}
	if s := scores(id); s["taxes"] != nil || s["header"] == nil {
		t.Fatalf("scores: %v", s)
	}

	// A rerun with another model checks the same fields.
	rerun := e.do("POST", url+"/"+id+"/rerun", `{"model_ids":["vis:2"]}`, admin.cookie)
	if rerun.Code != 202 {
		t.Fatalf("rerun: %d %s", rerun.Code, rerun.Body)
	}
	child := rerun.json(t)
	if s := scoring(child); len(s["ignore"].([]any)) != 3 {
		t.Fatalf("rerun scoring: %v", s)
	}
	scores(child["id"].(string))
	full := e.do("POST", url+"/"+id+"/rerun", `{"experiment":{"scoring":null}}`, admin.cookie).json(t)
	if s := scoring(full); s != nil {
		t.Fatalf("cleared scoring: %v", s)
	}
	if s := scores(full["id"].(string)); s["taxes"] == nil {
		t.Fatalf("scores: %v", s)
	}
	cmp := e.do("GET", url+"/compare?runs="+id+","+child["id"].(string)+","+full["id"].(string), nil, admin.cookie).json(t)
	reasons := cmp["comparable"].(map[string]any)["reasons"].([]any)
	if len(reasons) != 1 || reasons[0].(map[string]any)["code"] != "scored_fields_changed" || reasons[0].(map[string]any)["run_ids"].([]any)[0] != full["id"] {
		t.Fatalf("reasons: %v", reasons)
	}

	for body, want := range map[string]string{
		`{"experiment":{"scoring":{"ignore":["nope"]}}}`:           "nope",
		`{"experiment":{"scoring":{"ignore":"total"}}}`:            "valid list",
		`{"experiment":{"scoring":{"merge_card_payments":"yes"}}}`: "valid boolean",
		`{"experiment":{"scoring":[]}}`:                            "valid dictionary",
		`{"experiment":{"numbers_only":true,"scoring":{"ignore":["merchant_name","subtotal","discount_total","tax_total","tip","total","line_items.quantity","line_items.unit_price","line_items.total_price","taxes.rate","taxes.amount"]}}}`: "at least one",
	} {
		if r := e.do("POST", url, body, admin.cookie); r.Code != 422 || !strings.Contains(r.Body.String(), want) {
			t.Errorf("%s: %d %s", body, r.Code, r.Body)
		}
	}
}
