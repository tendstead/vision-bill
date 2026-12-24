package benchmark

import (
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/llm"
)

// mergeRows adds every row to the first one with the same key.
func mergeRows[T any](rows []T, key func(T) string, add func(sum *T, row T)) []T {
	out := make([]T, 0, len(rows))
	first := map[string]int{}
	for _, row := range rows {
		k := key(row)
		if i, ok := first[k]; ok {
			add(&out[i], row)
			continue
		}
		first[k] = len(out)
		out = append(out, row)
	}
	return out
}

// withMergedRows combines line items with the same name and unit price, like
// the receipt editor does. An ignored name does not keep rows apart.
func withMergedRows(r *domain.Receipt, scoring ScoringOptions) *domain.Receipt {
	out := *r
	out.LineItems = mergeRows(r.LineItems, func(it domain.LineItem) string {
		if !scoring.checks("line_items.description") {
			return it.UnitPrice.String()
		}
		return it.UnitPrice.String() + "|" + strings.ToLower(normalizeText(it.Description).(string))
	}, func(sum *domain.LineItem, it domain.LineItem) {
		sum.Quantity = sum.Quantity.Add(it.Quantity)
		sum.TotalPrice = sum.TotalPrice.Add(it.TotalPrice)
		sum.Deposit = sum.Deposit.Add(it.Deposit)
		sum.Tags = slices.Clone(sum.Tags)
		for _, tag := range it.Tags {
			if !slices.Contains(sum.Tags, tag) {
				sum.Tags = append(sum.Tags, tag)
			}
		}
	})
	return &out
}

// mergedLines combines the rows of a numbers-only extraction. They have no
// names, so the unit price alone identifies them.
func mergedLines(lines []llm.FocusedLine) []llm.FocusedLine {
	add := func(a, b *decimal.Decimal) *decimal.Decimal {
		sum := a.Add(*b)
		return &sum
	}
	return mergeRows(lines, func(line llm.FocusedLine) string { return line.UnitPrice.String() },
		func(sum *llm.FocusedLine, line llm.FocusedLine) {
			sum.Quantity = add(sum.Quantity, line.Quantity)
			sum.TotalPrice = add(sum.TotalPrice, line.TotalPrice)
		})
}
