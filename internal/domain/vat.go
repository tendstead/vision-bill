package domain

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

var (
	vatName           = regexp.MustCompile(`(?i)(^|[^\pL\pN])(vat|mwst\.?|ust\.?|mehrwertsteuer|umsatzsteuer|value[ -]added tax)([^\pL\pN]|$)`)
	printedPercentage = regexp.MustCompile(`[+-]?[0-9]+(?:[.,][0-9]+)?[\s\p{Zs}]*%`)
	one               = decimal.NewFromInt(1)
	hundred           = decimal.NewFromInt(100)
)

// IsVAT identifies explicitly labeled VAT rows without classifying other taxes.
func IsVAT(name string) bool { return vatName.MatchString(name) }

// VATLabel formats a normalized rate using its exact decimal value.
func VATLabel(rate decimal.Decimal) string { return "VAT " + rate.Shift(2).String() + "%" }

// ExtractedTaxRate interprets only model output. Raw text is retained for review.
func ExtractedTaxRate(input any, label string) (rate *decimal.Decimal, raw string, issue string) {
	switch value := input.(type) {
	case nil:
		return nil, "", "missing"
	case json.Number:
		raw = value.String()
	case string:
		raw = value
	default:
		return nil, "", "ambiguous"
	}

	value := strings.TrimSpace(raw)
	if value == "" {
		return nil, raw, "missing"
	}
	explicitPercent := strings.HasSuffix(value, "%")
	if explicitPercent {
		value = strings.TrimSuffix(value, "%")
	}
	d, ok := parseDecimalString(strings.ReplaceAll(value, ",", "."))
	if !ok || d.IsNegative() || d.GreaterThan(hundred) {
		return nil, raw, "ambiguous"
	}

	switch {
	case explicitPercent || d.GreaterThan(one):
		d = d.Shift(-2)
	case d.Equal(one):
		// A single explicit percentage on this row can distinguish 1% from 100%.
		matches := printedPercentage.FindAllString(label, -1)
		if len(matches) == 1 {
			printed, _, _ := ExtractedTaxRate(matches[0], "")
			if printed != nil && (printed.Equal(one) || printed.Equal(one.Shift(-2))) {
				return printed, raw, ""
			}
		}
		return nil, raw, "ambiguous"
	}
	return &d, raw, ""
}

var genericTax = regexp.MustCompile(`(?i)^\s*(?:(?:tax|steuer|tax rate)\s*[:#-]?\s*)?(?:[a-z]|a/b|[0-9]+)?\s*(?:[0-9]+(?:[.,][0-9]+)?\s*%)?\s*$`)

func GenericTax(name string) bool { return genericTax.MatchString(name) }

// PrintedVAT accepts one complete percentage, never a suffix of a decimal.
func PrintedVAT(label string) (*decimal.Decimal, bool) {
	matches := printedPercentage.FindAllStringIndex(label, -1)
	if len(matches) == 0 {
		return nil, strings.Contains(label, "%")
	}
	if len(matches) != 1 || strings.Count(label, "%") != 1 {
		return nil, true
	}
	start, end := matches[0][0], matches[0][1]
	before, _ := utf8.DecodeLastRuneInString(label[:start])
	after, _ := utf8.DecodeRuneInString(label[end:])
	if unicode.IsLetter(before) || unicode.IsNumber(before) || before == ',' || before == '.' || unicode.IsLetter(after) || unicode.IsNumber(after) {
		return nil, true
	}
	rate, _, issue := ExtractedTaxRate(label[start:end], "")
	return rate, issue != ""
}
