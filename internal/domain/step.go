package domain

import (
	"encoding/json"
	"strconv"
)

// ProcessingStep is one recorded step of a submission processed in test mode.
type ProcessingStep struct {
	Name      string          `json:"name"`
	Data      json.RawMessage `json:"data"`
	CreatedAt Timestamp       `json:"created_at"`
}

// ReceiptSnapshot is the content of a receipt at one processing step. Extracted
// and stored receipts share this form, so that steps can be compared.
type ReceiptSnapshot struct {
	MerchantName    string         `json:"merchant_name"`
	MerchantAddress *string        `json:"merchant_address"`
	ReceiptNumber   *string        `json:"receipt_number"`
	Date            Date           `json:"date"`
	Time            *string        `json:"time"`
	Currency        string         `json:"currency"`
	Category        string         `json:"category"`
	PaymentMethod   string         `json:"payment_method"`
	Subtotal        string         `json:"subtotal"`
	DiscountTotal   string         `json:"discount_total"`
	TaxTotal        string         `json:"tax_total"`
	Tip             *string        `json:"tip"`
	Total           string         `json:"total"`
	LineItems       []ItemSnapshot `json:"line_items"`
	Taxes           []TaxSnapshot  `json:"taxes"`
}

// ItemSnapshot is a line item of a ReceiptSnapshot.
type ItemSnapshot struct {
	Description      string   `json:"description"`
	Quantity         string   `json:"quantity"`
	UnitPrice        string   `json:"unit_price"`
	TotalPrice       string   `json:"total_price"`
	Deposit          string   `json:"deposit"`
	SpendingCategory string   `json:"spending_category"`
	Tags             []string `json:"tags"`
	SourceImage      *int     `json:"source_image,omitempty"`
}

// TaxSnapshot is a tax row of a ReceiptSnapshot.
type TaxSnapshot struct {
	Name   string  `json:"name"`
	Rate   *string `json:"rate"`
	Amount string  `json:"amount"`
}

// SnapshotReceipt captures an extracted receipt.
func SnapshotReceipt(r *Receipt) ReceiptSnapshot {
	out := ReceiptSnapshot{
		MerchantName: r.MerchantName, MerchantAddress: r.MerchantAddress, ReceiptNumber: r.ReceiptNumber,
		Date: r.Date, Time: r.Time, Currency: r.Currency, Category: r.Category, PaymentMethod: r.PaymentMethod,
		Subtotal: r.Subtotal.String(), DiscountTotal: r.DiscountTotal.String(), TaxTotal: r.TaxTotal.String(),
		Total: r.Total.String(), LineItems: []ItemSnapshot{}, Taxes: []TaxSnapshot{},
	}
	if r.Tip != nil {
		tip := r.Tip.String()
		out.Tip = &tip
	}
	for _, it := range r.LineItems {
		out.LineItems = append(out.LineItems, ItemSnapshot{it.Description, it.Quantity.String(), it.UnitPrice.String(),
			it.TotalPrice.String(), it.Deposit.String(), it.SpendingCategory, it.Tags, it.SourceImage})
	}
	for _, tax := range r.Taxes {
		row := TaxSnapshot{Name: tax.Name, Amount: tax.Amount.String()}
		if tax.Rate != nil {
			rate := tax.Rate.String()
			row.Rate = &rate
		}
		out.Taxes = append(out.Taxes, row)
	}
	return out
}

// SnapshotStored captures a stored receipt.
func SnapshotStored(d *ReceiptWithDetails) ReceiptSnapshot {
	r := d.Receipt
	out := ReceiptSnapshot{
		MerchantName: r.MerchantName, MerchantAddress: r.MerchantAddress, ReceiptNumber: r.ReceiptNumber,
		Date: r.Date, Time: r.Time, Currency: r.Currency, Category: r.Category, PaymentMethod: r.PaymentMethod,
		Subtotal: string(r.Subtotal), DiscountTotal: string(r.DiscountTotal), TaxTotal: string(r.TaxTotal),
		Tip: (*string)(r.Tip), Total: string(r.Total), LineItems: []ItemSnapshot{}, Taxes: []TaxSnapshot{},
	}
	for _, it := range d.LineItems {
		out.LineItems = append(out.LineItems, ItemSnapshot{Description: it.Description, Quantity: formatFloat(it.Quantity),
			UnitPrice: string(it.UnitPrice), TotalPrice: string(it.TotalPrice), Deposit: string(it.Deposit),
			SpendingCategory: it.SpendingCategory, Tags: it.Tags})
	}
	for _, tax := range d.Taxes {
		row := TaxSnapshot{Name: tax.Name, Amount: string(tax.Amount)}
		if tax.Rate != nil {
			rate := formatFloat(*tax.Rate)
			row.Rate = &rate
		}
		out.Taxes = append(out.Taxes, row)
	}
	return out
}

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
