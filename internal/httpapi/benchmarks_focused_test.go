package httpapi

import (
	"context"
	"strings"
	"testing"
)

func TestBenchmarkNumbersOnlyWorkerAndReevaluation(t *testing.T) {
	e := newEnv(t, true)
	admin := e.user(t, "admin", true)
	rid := e.verifiedReceiptWithPhoto(t, admin, pngData)
	const focusedReply = `{"merchant_name":"shop","subtotal":"1.00","total":"1.00","taxes":[],"line_items":[{"quantity":1,"unit_price":"1.00","total_price":"1.00"}]}`
	e.provider.set(false, focusedReply)

	create := e.do("POST", "/api/v1/benchmarks", `{"model_ids":["vis:1"],"experiment":{"numbers_only":true}}`, admin.cookie)
	if create.Code != 202 {
		t.Fatalf("create: %d %s", create.Code, create.Body)
	}
	run := create.json(t)
	options := run["experiment"].(map[string]any)["options"].(map[string]any)
	if options["numbers_only"] != true {
		t.Fatalf("options: %v", options)
	}
	runURL := "/api/v1/benchmarks/" + run["id"].(string)
	e.drain(t)
	status := e.do("GET", runURL, nil, admin.cookie).json(t)
	summary := status["summaries"].([]any)[0].(map[string]any)
	if summary["succeeded"] != 1.0 || summary["average_score"] != nil || summary["average_confidence"] != nil {
		t.Fatalf("summary: %v", summary)
	}
	items := e.do("GET", runURL+"/results", nil, admin.cookie).json2(t)
	if len(items) != 1 || items[0]["success"] != true {
		t.Fatalf("results: %v", items)
	}
	scores := items[0]["scores"].(map[string]any)
	actual := items[0]["actual"].(map[string]any)
	row := actual["line_items"].([]any)[0].(map[string]any)
	if scores["numbers"] != 1.0 || scores["merchant"] != 1.0 || scores["normalized"] != nil || actual["date"] != nil || row["description"] != nil {
		t.Fatalf("result: %v", items[0])
	}

	e.provider.set(false, strings.Replace(focusedReply, `"total":"1.00"`, `"total":"1.01"`, 1))
	re := e.do("POST", runURL+"/reevaluate", `{"receipt_id":"`+rid+`","model_id":"vis:1"}`, admin.cookie)
	if re.Code != 200 {
		t.Fatalf("reevaluate: %d %s", re.Code, re.Body)
	}
	if scores := re.json(t)["scores"].(map[string]any); scores["numbers"] == 1.0 || scores["merchant"] != 1.0 {
		t.Fatalf("reevaluate scores: %v", scores)
	}

	e.provider.set(false, modelReceipt)
	rerun := e.do("POST", runURL+"/rerun", `{"experiment":{"numbers_only":false}}`, admin.cookie)
	if rerun.Code != 202 {
		t.Fatalf("rerun: %d %s", rerun.Code, rerun.Body)
	}
	fullID := rerun.json(t)["id"].(string)
	e.drain(t)
	// Successful standard results created before the new metrics retain both
	// snapshots and can still serve as a control for focused extraction.
	if _, err := e.st.Pool.Exec(context.Background(), `
		UPDATE benchmark_results
		SET payload = jsonb_set(payload, '{scores}', (payload->'scores') - 'numbers' - 'merchant')
		WHERE run_id = $1::uuid`, fullID); err != nil {
		t.Fatal(err)
	}
	compare := e.do("GET", "/api/v1/benchmarks/compare?runs="+run["id"].(string)+","+fullID, nil, admin.cookie)
	if compare.Code != 200 {
		t.Fatalf("compare: %d %s", compare.Code, compare.Body)
	}
	response := compare.json(t)
	focusedSummary := response["runs"].([]any)[0].(map[string]any)["summaries"].([]any)[0].(map[string]any)
	if focusedSummary["average_score"] != nil || focusedSummary["average_confidence"] != nil {
		t.Fatalf("focused comparison summary: %v", focusedSummary)
	}
	pair := response["receipts"].([]any)[0].(map[string]any)["cells"].([]any)
	focused, full := pair[0].(map[string]any), pair[1].(map[string]any)
	for _, cell := range []map[string]any{focused, full} {
		score := cell["scores"].(map[string]any)
		if score["numbers"] != 1.0 || score["merchant"] != 1.0 {
			t.Fatalf("shared metrics absent: %v", cell)
		}
	}
	if focused["score"] != nil || full["score"] != 1.0 || full["score_delta"] != nil {
		t.Fatalf("full and focused overall scores: %v", pair)
	}
}

func TestNumbersOnlyExperimentValidatesBoolean(t *testing.T) {
	_, errs := parseExperiment(map[string]any{"numbers_only": "true"})
	if len(errs) != 1 || errs[0].Type != "bool_type" {
		t.Fatalf("expected numbers_only boolean error, got %v", errs)
	}
}
