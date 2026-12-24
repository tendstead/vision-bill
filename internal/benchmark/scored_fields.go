package benchmark

import (
	"encoding/json"
	"slices"
	"strings"
)

// ScoringOptions choose what a run counts. They never change what the model is
// asked for. The zero value checks every field, and storing the ignored fields
// keeps fields added later checked by default.
type ScoringOptions struct {
	Ignore []string `json:"ignore,omitempty"`
	// MergeCardPayments counts credit_card and debit_card as the same payment method.
	MergeCardPayments bool `json:"merge_card_payments,omitempty"`
	// MergeIdenticalRows compares the sums of identical line items, so it does
	// not matter whether a receipt lists them combined or one by one.
	MergeIdenticalRows bool `json:"merge_identical_rows,omitempty"`
}

// ScoredFields are the names ScoringOptions.Ignore accepts.
var ScoredFields = []string{
	"merchant_name", "merchant_address", "receipt_number", "date", "time", "currency", "payment_method",
	"subtotal", "discount_total", "tax_total", "tip", "total",
	"line_items.description", "line_items.quantity", "line_items.unit_price", "line_items.total_price", "line_items.deposit",
	"taxes.name", "taxes.rate", "taxes.amount",
	"category", "line_items.spending_category", "line_items.tags",
}

// classificationFields count towards the classification score only.
var classificationFields = []string{"category", "line_items.spending_category", "line_items.tags"}

// focusedFields are the fields of a numbers-only extraction. Its deposits are
// ordinary rows, so line_items.deposit has no effect there.
var focusedFields = []string{
	"merchant_name", "subtotal", "discount_total", "tax_total", "tip", "total",
	"line_items.quantity", "line_items.unit_price", "line_items.total_price", "taxes.rate", "taxes.amount",
}

func (o ScoringOptions) checks(field string) bool { return !slices.Contains(o.Ignore, field) }

// count returns how many of the fields are checked.
func (o ScoringOptions) count(fields ...string) int {
	n := 0
	for _, f := range fields {
		if o.checks(f) {
			n++
		}
	}
	return n
}

func (o ScoringOptions) samePayment(a, b string) bool {
	card := func(m string) bool { return m == "credit_card" || m == "debit_card" }
	return a == b || o.MergeCardPayments && card(a) && card(b)
}

// ParseScoring reads a selection that is applied to finished runs.
func ParseScoring(raw string) (*ScoringOptions, error) {
	var o ScoringOptions
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o); err != nil {
		return nil, userErr("scoring must be a JSON object with ignore, merge_card_payments and merge_identical_rows")
	}
	o, err := o.normalized(false)
	return &o, err
}

// normalized validates the field names and brings equal selections into the same form.
func (o ScoringOptions) normalized(numbersOnly bool) (ScoringOptions, error) {
	var ignore []string
	for _, f := range ScoredFields {
		if slices.Contains(o.Ignore, f) {
			ignore = append(ignore, f)
		}
	}
	for _, f := range o.Ignore {
		if !slices.Contains(ScoredFields, f) {
			return o, userErr("Unknown benchmark field: %s", f)
		}
	}
	o.Ignore = ignore
	o.MergeCardPayments = o.MergeCardPayments && o.checks("payment_method")
	o.MergeIdenticalRows = o.MergeIdenticalRows && slices.ContainsFunc(ScoredFields, func(f string) bool {
		return strings.HasPrefix(f, "line_items.") && o.checks(f)
	})
	extraction := focusedFields
	if !numbersOnly {
		extraction = slices.DeleteFunc(slices.Clone(ScoredFields), func(f string) bool { return slices.Contains(classificationFields, f) })
	}
	if o.count(extraction...) == 0 {
		return o, userErr("Select at least one extracted field to check")
	}
	return o, nil
}

func (o ScoringOptions) equal(other ScoringOptions) bool {
	return o.MergeCardPayments == other.MergeCardPayments && o.MergeIdenticalRows == other.MergeIdenticalRows &&
		slices.Equal(o.Ignore, other.Ignore)
}

// rowKey is the text rows are aligned by: the name, or the checked values when
// the name is ignored.
func (o ScoringOptions) rowKey(nameField, name string, values map[string]string) string {
	if o.checks(nameField) {
		return normalizeText(name).(string)
	}
	var key []string
	for _, f := range ScoredFields {
		if v, ok := values[f]; ok && o.checks(f) {
			key = append(key, v)
		}
	}
	if len(key) == 0 {
		return normalizeText(name).(string)
	}
	return strings.Join(key, "|")
}
