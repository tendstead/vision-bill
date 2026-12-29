package benchmark

import (
	"math"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestIgnoredFieldsCountNowhere(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change []string
		ignore []string
	}{
		{"payment method", []string{`"cash"`, `"credit_card"`}, []string{"payment_method"}},
		{"line item names", []string{`"Milk"`, `"Whole milk"`}, []string{"line_items.description"}},
		{"unit price", []string{`"unit_price": "1.50"`, `"unit_price": "1.00"`}, []string{"line_items.unit_price"}},
		{"total and merchant", []string{`"total": "3.57"`, `"total": "9.99"`, `"Shop"`, `"Other"`}, []string{"total", "merchant_name"}},
		{"tax name", []string{`"VAT"`, `"MwSt"`}, []string{"taxes.name"}},
		{"categories and tags", []string{`"grocery"`, `"restaurant"`, `"bread_bakery"`, `"milk"`, `["dairy"]`, `[]`}, classificationFields},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expected, actual := parse(t, base), parse(t, replace(base, tc.change...))
			if d := DetailedScore(expected, actual, true, ScoringOptions{}); d.Scores["normalized"] == 1.0 && d.Scores["classification"] == 1.0 {
				t.Fatalf("the change must matter by default: %v", d.Scores)
			}
			d := DetailedScore(expected, actual, true, ScoringOptions{Ignore: tc.ignore})
			for _, name := range []string{"strict", "normalized", "numbers", "ordered_items"} {
				if s := d.Scores[name].(float64); math.Abs(s-1) > 1e-9 {
					t.Errorf("%s = %v", name, s)
				}
			}
			if c := d.Scores["classification"]; c != nil && c != 1.0 {
				t.Errorf("classification = %v", c)
			}
			if len(d.Differences) != 0 {
				t.Errorf("differences: %+v", d.Differences)
			}
		})
	}
}

func TestFullyIgnoredGroupLeavesTheOverallScore(t *testing.T) {
	// Without its rows this extraction only has the header, totals and taxes right.
	actual := parse(t, base)
	actual.LineItems = nil
	d := DetailedScore(parse(t, base), actual, false, ScoringOptions{Ignore: groupFields["line_items"]})
	if s := d.Scores["normalized"].(float64); math.Abs(s-1) > 1e-9 || d.Scores["line_items"] != nil || d.Scores["ordered_items"] != nil || d.Scores["numbers"] != 1.0 {
		t.Fatalf("%v", d.Scores)
	}
	if len(d.Differences) != 0 {
		t.Fatalf("%+v", d.Differences)
	}
	// One wrong header field weighs 0.20 of the remaining 0.70.
	actual.Currency = "USD"
	d = DetailedScore(parse(t, base), actual, false, ScoringOptions{Ignore: groupFields["line_items"]})
	if s := d.Scores["normalized"].(float64); math.Abs(s-(1-0.2/7/0.7)) > 1e-9 {
		t.Fatalf("normalized %v", s)
	}
}

func TestMergedCardPaymentsAreEquivalent(t *testing.T) {
	merge := ScoringOptions{MergeCardPayments: true}
	debit, credit := parse(t, replace(base, `"cash"`, `"debit_card"`)), parse(t, replace(base, `"cash"`, `"credit_card"`))
	d := DetailedScore(debit, credit, false, merge)
	if d.Scores["header"] != 1.0 || len(d.Differences) != 1 || !d.Differences[0].Equivalent {
		t.Fatalf("%v %+v", d.Scores, d.Differences)
	}
	if d := DetailedScore(debit, parse(t, base), false, merge); d.Scores["header"] == 1.0 {
		t.Fatal("cash is not a card payment")
	}
	if d := DetailedScore(debit, credit, false, ScoringOptions{}); d.Scores["header"] == 1.0 {
		t.Fatal("cards differ by default")
	}
}

func TestIgnoredDepositsDoNotAddRows(t *testing.T) {
	expected, actual := parse(t, base), parse(t, base)
	expected.LineItems[0].Deposit = decimal.RequireFromString("0.50")
	if d := DetailedScore(expected, actual, false, ScoringOptions{}); d.Scores["numbers"] == 1.0 {
		t.Fatal("a missing deposit counts by default")
	}
	d := DetailedScore(expected, actual, false, ScoringOptions{Ignore: []string{"line_items.deposit"}})
	if d.Scores["numbers"] != 1.0 || d.Scores["line_items"] != 1.0 {
		t.Fatalf("%v", d.Scores)
	}
}

func TestScoringOptionsAreValidated(t *testing.T) {
	o, err := ScoringOptions{Ignore: []string{"total", "payment_method", "total"}, MergeCardPayments: true}.normalized(false)
	if err != nil || !o.equal(ScoringOptions{Ignore: []string{"payment_method", "total"}}) {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err := (ScoringOptions{Ignore: []string{"nope"}}).normalized(false); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("unknown field: %v", err)
	}
	if _, err := (ScoringOptions{Ignore: ScoredFields[:20]}).normalized(false); err == nil {
		t.Fatal("a run must check at least one extracted field")
	}
	if _, err := (ScoringOptions{Ignore: focusedFields}).normalized(false); err != nil {
		t.Fatal(err)
	}
	if _, err := (ScoringOptions{Ignore: focusedFields}).normalized(true); err == nil {
		t.Fatal("numbers-only has none of the remaining fields")
	}
}

func TestComparabilityReportsDifferentScoredFields(t *testing.T) {
	first, second := testCompareRun("first", "model", "digest", "endpoint"), testCompareRun("second", "model", "digest", "endpoint")
	second.manifest.Options.Scoring = ScoringOptions{Ignore: []string{"payment_method"}}
	assertReasonCodes(t, testComparability(first, second), []string{"scored_fields_changed"})
	first.manifest.Options.Scoring = second.manifest.Options.Scoring
	assertReasonCodes(t, testComparability(first, second), nil)
}
