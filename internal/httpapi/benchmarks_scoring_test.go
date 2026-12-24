package httpapi

import (
	"net/url"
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

	created := e.do("POST", url, `{"model_ids":["vis:1"],"experiment":{"scoring":{"ignore":["taxes.name","taxes.rate","taxes.amount"],"merge_card_payments":true,"merge_identical_rows":true}}}`, admin.cookie)
	if created.Code != 202 {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	parent := created.json(t)
	id := parent["id"].(string)
	if s := scoring(parent); len(s["ignore"].([]any)) != 3 || s["merge_card_payments"] != true || s["merge_identical_rows"] != true {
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

func TestFinishedBenchmarksAreRescoredWithoutTheModel(t *testing.T) {
	e := newEnv(t, true)
	admin := e.user(t, "admin", true)
	e.verifiedReceiptWithPhoto(t, admin, pngData)
	wrong := strings.Replace(modelReceipt, `"merchant_name"`, `"payment_method": "mobile_payment", "merchant_name"`, 1)
	e.provider.set(false, wrong)
	const base = "/api/v1/benchmarks"
	create := func(body string) string {
		t.Helper()
		id := e.do("POST", base, body, admin.cookie).json(t)["id"].(string)
		e.drain(t)
		return id
	}
	first := create(`{"model_ids":["vis:1"]}`)
	second := create(`{"model_ids":["vis:1"],"experiment":{"scoring":{"ignore":["payment_method"]}}}`)
	query := func(scoring string) string { return "scoring=" + url.QueryEscape(scoring) }
	header := func(suffix string) (float64, map[string]any) {
		t.Helper()
		item := e.do("GET", base+"/"+first+"/results?"+suffix, nil, admin.cookie).json2(t)[0]
		for _, f := range item["fields"].([]any) {
			if f := f.(map[string]any); f["path"] == "payment_method" {
				return item["scores"].(map[string]any)["header"].(float64), f
			}
		}
		t.Fatalf("no payment method: %v", item["fields"])
		return 0, nil
	}
	const ignore = `{"ignore":["payment_method"]}`
	before, field := header("")
	if field["status"] != "wrong" || field["counted"] != true || field["actual"] != "mobile_payment" {
		t.Fatalf("field: %v", field)
	}
	after, field := header(query(ignore))
	if after <= before || field["counted"] != false {
		t.Fatalf("header %v -> %v, %v", before, after, field)
	}
	if again, _ := header(""); again != before {
		t.Fatalf("the stored score changed: %v -> %v", before, again)
	}

	// One shared selection makes runs with different selections comparable.
	candidate := func(suffix string) any {
		return e.do("GET", base+"/"+first+"/candidates?"+suffix, nil, admin.cookie).json2(t)[0]["selectable"]
	}
	if candidate("") != false || candidate(query(ignore)) != true {
		t.Fatalf("selectable: %v, %v", candidate(""), candidate(query(ignore)))
	}
	cmp := e.do("GET", base+"/compare?runs="+first+","+second+"&"+query(ignore), nil, admin.cookie).json(t)
	if cmp["comparable"].(map[string]any)["comparable"] != true {
		t.Fatalf("comparable: %v", cmp["comparable"])
	}
	var averages []any
	for _, r := range cmp["runs"].([]any) {
		averages = append(averages, r.(map[string]any)["summaries"].([]any)[0].(map[string]any)["average_score"])
	}
	stored := e.do("GET", base+"/"+second, nil, admin.cookie).json(t)["summaries"].([]any)[0].(map[string]any)["average_score"]
	if averages[0] == nil || averages[0] != averages[1] || averages[1] != stored {
		t.Fatalf("averages %v, stored %v", averages, stored)
	}

	for _, bad := range []string{`{"ignore":["nope"]}`, `[]`, `x`} {
		for _, path := range []string{"/" + first + "/results?", "/" + first + "/candidates?", "/compare?runs=" + first + "&"} {
			if r := e.do("GET", base+path+query(bad), nil, admin.cookie); r.Code != 422 {
				t.Errorf("%s%s: %d", path, bad, r.Code)
			}
		}
	}
}
