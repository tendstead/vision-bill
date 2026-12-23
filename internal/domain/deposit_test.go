package domain

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestAttachDeposits(t *testing.T) {
	row := func(name, category, total string) LineItem {
		return LineItem{Description: name, SpendingCategory: category, Quantity: decimal.NewFromInt(1), TotalPrice: decimal.RequireFromString(total)}
	}
	drink, deposit := row("Energy drink", "soft_drinks", "0.99"), row("Pfand", "deposit", "0.25")
	for name, tc := range map[string]struct {
		in       []LineItem
		rows     int
		deposits []string
	}{
		"below each item":    {[]LineItem{drink, deposit, drink, deposit}, 2, []string{"0.25", "0.25"}},
		"named only":         {[]LineItem{drink, row("Einwegpfand 0,25", "unknown", "0.25")}, 1, []string{"0.25"}},
		"unclear sequence":   {[]LineItem{drink, drink, deposit, deposit}, 4, []string{"0", "0", "0", "0"}},
		"returned bottles":   {[]LineItem{drink, row("Leergut", "deposit", "-0.25")}, 2, []string{"0", "0"}},
		"first row":          {[]LineItem{deposit, drink}, 2, []string{"0", "0"}},
		"already attached":   {AttachDeposits([]LineItem{drink, deposit}), 1, []string{"0.25"}},
		"below a credit row": {[]LineItem{row("Discount", "other", "-1"), deposit}, 2, []string{"0", "0"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := AttachDeposits(tc.in)
			if len(got) != tc.rows {
				t.Fatalf("rows = %d, want %d", len(got), tc.rows)
			}
			for i, want := range tc.deposits {
				if !got[i].Deposit.Equal(decimal.RequireFromString(want)) {
					t.Errorf("row %d deposit = %s, want %s", i, got[i].Deposit, want)
				}
			}
		})
	}
}
