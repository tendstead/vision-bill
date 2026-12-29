package benchmark

import (
	"encoding/json"
	"reflect"
	"testing"
)

func fieldByPath(t *testing.T, d Detail, path string) FieldResult {
	t.Helper()
	for _, f := range d.Fields {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("no field %s in %+v", path, d.Fields)
	return FieldResult{}
}

func TestFieldResultsListCorrectWrongAndIgnoredValues(t *testing.T) {
	expected, actual := parse(t, base), parse(t, replace(base, `"total": "3.57"`, `"total": "9.99"`, `"cash"`, `"credit_card"`))
	d := DetailedScore(expected, actual, true, ScoringOptions{Ignore: []string{"payment_method"}})
	if f := fieldByPath(t, d, "merchant_name"); f.Status != fieldCorrect || !f.Counted || f.Expected != "Shop" {
		t.Errorf("%+v", f)
	}
	if f := fieldByPath(t, d, "total"); f.Status != fieldWrong || f.Expected != "3.57" || f.Actual != "9.99" {
		t.Errorf("%+v", f)
	}
	if f := fieldByPath(t, d, "payment_method"); f.Status != fieldWrong || f.Counted {
		t.Errorf("%+v", f)
	}
	fieldByPath(t, d, "category")

	actual.LineItems = nil
	d = DetailedScore(expected, actual, false, ScoringOptions{})
	if f := fieldByPath(t, d, "line_items[0].total_price"); f.Status != fieldMissing || f.Actual != nil || f.Field != "line_items.total_price" {
		t.Errorf("%+v", f)
	}
	d = DetailedScore(actual, expected, false, ScoringOptions{})
	if f := fieldByPath(t, d, "line_items[extra:0].description"); f.Status != fieldExtra || f.Expected != nil {
		t.Errorf("%+v", f)
	}
}

func TestRescoringStoredValuesMatchesTheOriginalScore(t *testing.T) {
	expected, actual := parse(t, base), parse(t, replace(base, `"unit_price": "1.50"`, `"unit_price": "1.00"`, `"VAT"`, `"MwSt"`))
	expected.LineItems[0].Deposit = expected.LineItems[0].TotalPrice
	e, _ := json.Marshal(Dump(expected))
	a, _ := json.Marshal(Dump(actual))
	for _, scoring := range []ScoringOptions{{}, {Ignore: []string{"line_items.unit_price", "taxes.name"}}} {
		want := DetailedScore(expected, actual, true, scoring)
		got, ok := rescore(e, a, ExperimentOptions{IncludeClassification: true, Scoring: scoring})
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v\nwant %+v", got, want)
		}
	}

	projected, read := focusReceipt(expected), focusReceipt(actual)
	e, _ = json.Marshal(projected)
	a, _ = json.Marshal(read)
	got, ok := rescore(e, a, ExperimentOptions{NumbersOnly: true})
	if want := focusedScore(projected, read, ScoringOptions{}); !ok || !reflect.DeepEqual(got.Scores, want.Scores) || len(got.Fields) != len(want.Fields) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if f := fieldByPath(t, got, "line_items[0].unit_price"); f.Status != fieldWrong {
		t.Errorf("%+v", f)
	}
	if _, ok := rescore(nil, a, ExperimentOptions{}); ok {
		t.Error("a result without stored values cannot be scored again")
	}
}
