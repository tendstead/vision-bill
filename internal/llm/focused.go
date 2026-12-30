package llm

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/tendstead/vision-bill/internal/domain"
)

//go:embed focused_schema.json
var focusedSchema string

// FocusedSchemaSHA256 fingerprints the benchmark-only validation schema.
func FocusedSchemaSHA256() string {
	sum := sha256.Sum256([]byte(focusedSchema))
	return hex.EncodeToString(sum[:])
}

// FocusedReceipt is the benchmark-only extraction of merchant and numeric fields.
type FocusedReceipt struct {
	MerchantName  string           `json:"merchant_name"`
	Subtotal      *decimal.Decimal `json:"subtotal"`
	DiscountTotal *decimal.Decimal `json:"discount_total"`
	TaxTotal      *decimal.Decimal `json:"tax_total"`
	Tip           *decimal.Decimal `json:"tip"`
	Total         *decimal.Decimal `json:"total"`
	LineItems     []FocusedLine    `json:"line_items"`
	Taxes         []FocusedTax     `json:"taxes"`
}

type FocusedLine struct {
	Quantity   *decimal.Decimal `json:"quantity"`
	UnitPrice  *decimal.Decimal `json:"unit_price"`
	TotalPrice *decimal.Decimal `json:"total_price"`
}

type FocusedTax struct {
	Rate   *decimal.Decimal `json:"rate"`
	Amount *decimal.Decimal `json:"amount"`
}

func focusedPrompt(imageCount int) string {
	order := "List every printed purchase or refund row in top-to-bottom order. "
	if imageCount > 1 {
		order += "The photos are in reading order and may overlap. Include each physical row once where photos overlap. "
	}
	return fmt.Sprintf("Read the merchant and monetary values from ONE receipt in %d ordered photos. ", imageCount) +
		order + "Keep genuinely repeated purchase rows. Use positive quantities and negative prices for refunds and returned deposits. " +
		"Use quantity 1 for a single item and use its line total for unit_price if no separate price is printed. " +
		"Preserve printed unit prices to four decimal places when present. " +
		"Read totals from printed values. Express tax rates as decimals (0.19 for 19%). " +
		"Copy merchant_name from printed text, or use an empty string if there is no printed name. " +
		"Use null for absent totals and tax rates, and [] when no rows apply. Do not invent missing values. " +
		"If unreadable, return only " + `{"error":{"code":"unreadable","message":"Which part needs a clearer photo"}}. ` +
		"Otherwise return only JSON matching this schema: " + focusedSchema
}

func parseFocusedResponse(response string) (*FocusedReceipt, error) {
	raw := replyJSON(response)
	if msg, ok := unreadableMessage(raw); ok {
		return nil, &UnreadableError{Message: truncateRunes(msg, 1000)}
	}
	var receipt struct {
		FocusedReceipt
		MerchantName *string `json:"merchant_name"`
		Taxes        []struct {
			Rate   any              `json:"rate"`
			Amount *decimal.Decimal `json:"amount"`
		} `json:"taxes"`
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&receipt); err != nil {
		return nil, &ValidationFailure{Detail: err.Error()}
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, &ValidationFailure{Detail: "expected exactly one JSON object"}
	}
	if receipt.MerchantName == nil || receipt.LineItems == nil || receipt.Taxes == nil {
		return nil, &ValidationFailure{Detail: "merchant_name, line_items and taxes are required"}
	}
	for i, item := range receipt.LineItems {
		if item.Quantity == nil || !item.Quantity.IsPositive() || item.UnitPrice == nil || item.TotalPrice == nil {
			return nil, &ValidationFailure{Detail: fmt.Sprintf("line_items[%d] requires a positive quantity, unit_price and total_price", i)}
		}
	}
	receipt.FocusedReceipt.Taxes = make([]FocusedTax, 0, len(receipt.Taxes))
	for i, tax := range receipt.Taxes {
		if tax.Amount == nil {
			return nil, &ValidationFailure{Detail: fmt.Sprintf("taxes[%d] requires amount", i)}
		}
		rate, _, _ := domain.ExtractedTaxRate(tax.Rate, "")
		receipt.FocusedReceipt.Taxes = append(receipt.FocusedReceipt.Taxes, FocusedTax{Rate: rate, Amount: tax.Amount})
	}
	receipt.FocusedReceipt.MerchantName = *receipt.MerchantName
	return &receipt.FocusedReceipt, nil
}
