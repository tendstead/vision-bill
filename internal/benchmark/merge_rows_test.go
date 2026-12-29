package benchmark

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/tendstead/vision-bill/internal/domain"
)

func drink(name, unit string, quantity int64) domain.LineItem {
	price, n := decimal.RequireFromString(unit), decimal.NewFromInt(quantity)
	return domain.LineItem{Description: name, SpendingCategory: "unknown", Quantity: n, UnitPrice: price,
		TotalPrice: price.Mul(n), Deposit: decimal.RequireFromString("0.25").Mul(n)}
}

func withItems(t *testing.T, items ...domain.LineItem) *domain.Receipt {
	t.Helper()
	r := parse(t, base)
	r.LineItems = items
	return r
}

func TestCombinedAndSeparateIdenticalRowsCountAsTheSame(t *testing.T) {
	combined := withItems(t, drink("Cola", "0.89", 3), drink("Water", "0.49", 1))
	separate := withItems(t, drink("Cola", "0.89", 1), drink("Water", "0.49", 1), drink("cola ", "0.89", 1), drink("Cola", "0.89", 1))
	merge := ScoringOptions{MergeIdenticalRows: true}
	for _, pair := range [][2]*domain.Receipt{{combined, separate}, {separate, combined}} {
		if d := DetailedScore(pair[0], pair[1], true, ScoringOptions{}); d.Scores["normalized"] == 1.0 || d.Scores["numbers"] == 1.0 {
			t.Fatalf("the rows differ by default: %v", d.Scores)
		}
		d := DetailedScore(pair[0], pair[1], true, merge)
		for _, name := range []string{"strict", "normalized", "numbers", "ordered_items"} {
			if s := d.Scores[name].(float64); math.Abs(s-1) > 1e-9 {
				t.Errorf("%s = %v", name, s)
			}
		}
		if len(d.Differences) != 0 || d.Rows["missing"]+d.Rows["extra"] != 0 {
			t.Errorf("%+v %v", d.Differences, d.Rows)
		}
		if s := focusedScore(focusReceipt(pair[0]), focusReceipt(pair[1]), merge).Scores["numbers"]; s != 1.0 {
			t.Errorf("numbers-only = %v", s)
		}
		// Stored values give the same result.
		e, _ := json.Marshal(Dump(pair[0]))
		a, _ := json.Marshal(Dump(pair[1]))
		if got, ok := rescore(e, a, ExperimentOptions{Scoring: merge}); !ok || got.Scores["line_items"] != 1.0 {
			t.Errorf("rescored: %v", got.Scores)
		}
	}
	if len(separate.LineItems) != 4 || !separate.LineItems[0].Quantity.Equal(decimal.NewFromInt(1)) {
		t.Fatal("scoring must not change the receipt")
	}
}

func TestMergedRowsStillShowRealMistakes(t *testing.T) {
	merge := ScoringOptions{MergeIdenticalRows: true}
	expected := withItems(t, drink("Cola", "0.89", 3))
	d := DetailedScore(expected, withItems(t, drink("Cola", "0.89", 1), drink("Cola", "0.89", 1)), false, merge)
	if f := fieldByPath(t, d, "line_items[0].quantity"); f.Status != fieldWrong || f.Expected != 3.0 || f.Actual != 2.0 {
		t.Errorf("a missed piece: %+v", f)
	}
	for _, other := range []domain.LineItem{drink("Cola", "0.79", 1), drink("Fanta", "0.89", 1)} {
		d := DetailedScore(expected, withItems(t, drink("Cola", "0.89", 2), other), false, merge)
		if d.Rows["extra"] != 1 {
			t.Errorf("%s at %s must stay a separate row: %v", other.Description, other.UnitPrice, d.Rows)
		}
	}
}

func TestMergingRowsNeedsACheckedLineItemField(t *testing.T) {
	ignore := append([]string{"line_items.spending_category", "line_items.tags"}, groupFields["line_items"]...)
	o, err := ScoringOptions{Ignore: ignore, MergeIdenticalRows: true}.normalized(false)
	if err != nil || o.MergeIdenticalRows {
		t.Fatalf("%+v %v", o, err)
	}
	if (ScoringOptions{MergeIdenticalRows: true}).equal(ScoringOptions{}) {
		t.Fatal("the selections differ")
	}
}
