package benchmark

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/llm"
)

// storedNumericScores supports comparisons with older results that captured
// both validated receipt snapshots before numeric scores were recorded.
func storedNumericScores(raw []byte, scoring ScoringOptions) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var snapshots [2]json.RawMessage
	if err := json.Unmarshal(raw, &snapshots); err != nil {
		return nil
	}
	expected, expectedIssues := domain.ParseReceipt(snapshots[0], domain.Options{})
	actual, actualIssues := domain.ParseReceipt(snapshots[1], domain.Options{})
	if expectedIssues != nil || actualIssues != nil {
		return nil
	}
	return focusedScore(focusReceipt(expected), focusReceipt(actual), scoring).Scores
}

// focusReceipt projects a standard receipt onto the exact fields the
// benchmark-only prompt extracts, before any description-based alignment.
func focusReceipt(r *domain.Receipt) *llm.FocusedReceipt {
	out := &llm.FocusedReceipt{
		MerchantName: r.MerchantName,
		Subtotal:     &r.Subtotal, DiscountTotal: &r.DiscountTotal, TaxTotal: &r.TaxTotal,
		Tip: r.Tip, Total: &r.Total,
		LineItems: make([]llm.FocusedLine, 0, len(r.LineItems)),
		Taxes:     make([]llm.FocusedTax, len(r.Taxes)),
	}
	for i := range r.LineItems {
		line := &r.LineItems[i]
		out.LineItems = append(out.LineItems, llm.FocusedLine{Quantity: &line.Quantity, UnitPrice: &line.UnitPrice, TotalPrice: &line.TotalPrice})
		// The receipt prints an attached deposit as its own row.
		if line.Deposit.IsPositive() && line.Quantity.IsPositive() {
			unit := line.Deposit.DivRound(line.Quantity, domain.UnitPriceScale)
			out.LineItems = append(out.LineItems, llm.FocusedLine{Quantity: &line.Quantity, UnitPrice: &unit, TotalPrice: &line.Deposit})
		}
	}
	for i := range r.Taxes {
		tax := &r.Taxes[i]
		out.Taxes[i] = llm.FocusedTax{Rate: tax.Rate, Amount: &tax.Amount}
	}
	return out
}

func focusedScore(expected, actual *llm.FocusedReceipt, scoring ScoringOptions) Detail {
	diffs := []difference{}
	fields := []FieldResult{}
	numericMatched, numericCount := 0, 0
	compare := func(path string, expected, actual *decimal.Decimal) bool {
		equal, counted := compareOptionalDecimal(expected, actual) == 0, scoring.checks(fieldName(path))
		fields = append(fields, FieldResult{path, fieldName(path), jsonValue(expected), jsonValue(actual), fieldStatus(true, equal), counted})
		if !counted {
			return true
		}
		numericCount++
		if equal {
			numericMatched++
			return true
		}
		diffs = append(diffs, difference{path, jsonValue(expected), jsonValue(actual), false})
		return false
	}

	var merchant any
	sameMerchant := strings.EqualFold(normalizeText(expected.MerchantName).(string), normalizeText(actual.MerchantName).(string))
	fields = append(fields, FieldResult{"merchant_name", "merchant_name", expected.MerchantName, actual.MerchantName,
		fieldStatus(expected.MerchantName == actual.MerchantName, sameMerchant), scoring.checks("merchant_name")})
	switch {
	case !scoring.checks("merchant_name"):
	case sameMerchant:
		merchant = 1.0
	default:
		merchant = 0.0
		diffs = append(diffs, difference{"merchant_name", expected.MerchantName, actual.MerchantName, false})
	}

	compare("subtotal", expected.Subtotal, actual.Subtotal)
	// Standard receipts model unreported discounts and taxes as zero.
	compare("discount_total", defaultZero(expected.DiscountTotal), defaultZero(actual.DiscountTotal))
	compare("tax_total", defaultZero(expected.TaxTotal), defaultZero(actual.TaxTotal))
	compare("tip", expected.Tip, actual.Tip)
	compare("total", expected.Total, actual.Total)

	rowFields := scoring.count("line_items.quantity", "line_items.unit_price", "line_items.total_price")
	taxFields := scoring.count("taxes.rate", "taxes.amount")
	matched, missing, extra := 0, 0, 0
	expectedLines, actualLines := expected.LineItems, actual.LineItems
	if scoring.MergeIdenticalRows {
		expectedLines, actualLines = mergedLines(expectedLines), mergedLines(actualLines)
	}
	for _, op := range opcodes(numericLineKeys(expectedLines, scoring), numericLineKeys(actualLines, scoring)) {
		paired := min(op.i2-op.i1, op.j2-op.j1)
		for offset := 0; offset < paired; offset++ {
			i, j := op.i1+offset, op.j1+offset
			path := fmt.Sprintf("line_items[%d]", i)
			e, a := expectedLines[i], actualLines[j]
			qty := compare(path+".quantity", e.Quantity, a.Quantity)
			unit := compare(path+".unit_price", e.UnitPrice, a.UnitPrice)
			total := compare(path+".total_price", e.TotalPrice, a.TotalPrice)
			if qty && unit && total {
				matched++
			}
		}
		for j := op.j1 + paired; j < op.j2; j++ {
			numericCount += rowFields
			extra++
			fields = append(fields, unpairedRow("line_items", "line_items[extra:"+strconv.Itoa(j)+"]", fieldExtra, actualLines[j], scoring)...)
			if rowFields > 0 {
				diffs = append(diffs, difference{"line_items[extra:" + strconv.Itoa(j) + "]", nil, jsonValue(actualLines[j]), false})
			}
		}
		for i := op.i1 + paired; i < op.i2; i++ {
			numericCount += rowFields
			missing++
			fields = append(fields, unpairedRow("line_items", "line_items["+strconv.Itoa(i)+"]", fieldMissing, expectedLines[i], scoring)...)
			if rowFields > 0 {
				diffs = append(diffs, difference{"line_items[" + strconv.Itoa(i) + "]", jsonValue(expectedLines[i]), nil, false})
			}
		}
	}

	// Tax rows form a set of rate/amount pairs whose printed position may vary.
	leftTaxes, rightTaxes := orderedTaxes(expected.Taxes), orderedTaxes(actual.Taxes)
	for i := 0; i < max(len(leftTaxes), len(rightTaxes)); i++ {
		path := fmt.Sprintf("taxes[%d]", i)
		switch {
		case i >= len(leftTaxes):
			fields = append(fields, unpairedRow("taxes", path, fieldExtra, rightTaxes[i], scoring)...)
			numericCount += taxFields
			if taxFields > 0 {
				diffs = append(diffs, difference{path, nil, jsonValue(rightTaxes[i]), false})
			}
		case i >= len(rightTaxes):
			fields = append(fields, unpairedRow("taxes", path, fieldMissing, leftTaxes[i], scoring)...)
			numericCount += taxFields
			if taxFields > 0 {
				diffs = append(diffs, difference{path, jsonValue(leftTaxes[i]), nil, false})
			}
		default:
			compare(path+".rate", leftTaxes[i].Rate, rightTaxes[i].Rate)
			compare(path+".amount", leftTaxes[i].Amount, rightTaxes[i].Amount)
		}
	}

	var numbers any
	if scoring.count(focusedFields[1:]...) > 0 {
		numbers = fraction(numericMatched, numericCount)
	}
	return Detail{
		Version:     DetailScoringVersion,
		Scores:      map[string]any{"numbers": numbers, "merchant": merchant},
		Differences: diffs,
		Fields:      fields,
		Rows:        map[string]int{"missing": missing, "extra": extra, "matched": matched},
		Checks:      map[string]any{},
	}
}

func numericLineKeys(lines []llm.FocusedLine, scoring ScoringOptions) []string {
	keys := make([]string, len(lines))
	for i, line := range lines {
		var key []string
		for _, v := range []struct {
			field string
			value *decimal.Decimal
		}{{"line_items.quantity", line.Quantity}, {"line_items.unit_price", line.UnitPrice}, {"line_items.total_price", line.TotalPrice}} {
			if scoring.checks(v.field) {
				key = append(key, v.value.String())
			}
		}
		keys[i] = strings.Join(key, "|")
	}
	return keys
}

func orderedTaxes(taxes []llm.FocusedTax) []llm.FocusedTax {
	out := slices.Clone(taxes)
	slices.SortFunc(out, func(a, b llm.FocusedTax) int {
		if order := compareOptionalDecimal(a.Rate, b.Rate); order != 0 {
			return order
		}
		return compareOptionalDecimal(a.Amount, b.Amount)
	})
	return out
}

func defaultZero(v *decimal.Decimal) *decimal.Decimal {
	if v == nil {
		zero := decimal.Zero
		return &zero
	}
	return v
}

func compareOptionalDecimal(a, b *decimal.Decimal) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	default:
		return a.Cmp(*b)
	}
}
