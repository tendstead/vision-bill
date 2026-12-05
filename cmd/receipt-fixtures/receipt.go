package main

import (
	"encoding/json"
	"math/rand/v2"
	"time"

	"github.com/shopspring/decimal"
)

type lineItem struct {
	Description string          `json:"description"`
	Quantity    json.Number     `json:"quantity"`
	UnitPrice   decimal.Decimal `json:"unit_price"`
	TotalPrice  decimal.Decimal `json:"total_price"`
	vatGroup    int
	section     string
	unit        string
	small       bool
}

type taxLine struct {
	Name   string          `json:"name"`
	Rate   decimal.Decimal `json:"rate"`
	Amount decimal.Decimal `json:"amount"`
	net    decimal.Decimal
	gross  decimal.Decimal
}

type receipt struct {
	Confidence      int              `json:"confidence"`
	MerchantName    string           `json:"merchant_name"`
	MerchantAddress string           `json:"merchant_address"`
	Date            string           `json:"date"`
	Time            string           `json:"time"`
	Currency        string           `json:"currency"`
	Category        string           `json:"category"`
	PaymentMethod   string           `json:"payment_method"`
	LineItems       []lineItem       `json:"line_items"`
	Taxes           []taxLine        `json:"taxes"`
	Subtotal        decimal.Decimal  `json:"subtotal"`
	DiscountTotal   *decimal.Decimal `json:"discount_total,omitempty"`
	TaxTotal        decimal.Decimal  `json:"tax_total"`
	Total           decimal.Decimal  `json:"total"`
	printedDate     string
	notice          []string
	footerAd        string
	marks           bool
}

type storeProfile struct {
	name, street, city, hours string
}

type product struct {
	label    string
	vatGroup int
	cents    int64
}

var groceryStores = []storeProfile{
	{"KIESELKORB MARKT", "Falterbogen 17", "00000 Musterhain", "Mo–Sa 08:00–20:00"},
	{"REGALKORB MARKT", "Finkenschleife 6", "00000 Fabelrode", "Mo–Sa 07:30–21:00"},
	{"ACKER & KORB", "Kornwinkel 8", "00000 Beispielgrund", "Mo–Sa 08:00–19:00"},
}

var groceryProducts = []product{
	{"Äpfel Elstar", 0, 149}, {"Haferdrink", 0, 129}, {"Roggenbrot", 0, 249},
	{"Bio Eier 6 St", 0, 319}, {"Jogh Natur", 0, 79}, {"Möhren 1 kg", 0, 159},
	{"Spülmittel Lim", 1, 199}, {"Küchenrolle", 1, 259},
}

func shortGrocery(seed uint64) (receipt, storeProfile) {
	// This stream belongs to receipt content. Photo effects will use their own streams.
	random := rand.New(rand.NewPCG(seed, 1))
	store := groceryStores[random.IntN(len(groceryStores))]
	date := time.Date(2026, 1, 1+random.IntN(365), 8+random.IntN(10), random.IntN(60), 0, 0, time.UTC)
	receipt := receipt{
		Confidence: 100, MerchantName: store.name, MerchantAddress: store.street + ", " + store.city,
		Date: date.Format(time.DateOnly), Time: date.Format("15:04"),
		printedDate: date.Format("02.01.2006"),
		Currency:    "EUR", Category: "grocery", PaymentMethod: "cash",
		Taxes: []taxLine{{Name: "MWST A", Rate: decimal.New(7, -2)}, {Name: "MWST B", Rate: decimal.New(19, -2)}},
	}
	items := []product{{"Hähnchen Nug", 0, 349}, {"Mineralwasser", 1, 119}, {"Pfand", 1, 25}}
	pool := random.Perm(len(groceryProducts))
	for _, index := range pool[:1+random.IntN(4)] {
		items = append(items, groceryProducts[index])
	}
	for _, item := range items {
		quantity := decimal.NewFromInt(int64(1 + random.IntN(3)))
		if item.label == "Pfand" {
			quantity = decimal.RequireFromString(receipt.LineItems[len(receipt.LineItems)-1].Quantity.String())
		}
		price := decimal.New(item.cents, -2)
		receipt.addItem(item, quantity, price, "", "", false)
	}
	receipt.totalTaxes()
	return receipt, store
}

func (receipt *receipt) addItem(item product, quantity, price decimal.Decimal, section, unit string, small bool) {
	lineTotal := price.Mul(quantity).Round(2)
	receipt.LineItems = append(receipt.LineItems, lineItem{
		Description: item.label, Quantity: json.Number(quantity.String()), UnitPrice: price, TotalPrice: lineTotal,
		vatGroup: item.vatGroup, section: section, unit: unit, small: small,
	})
	receipt.Taxes[item.vatGroup].gross = receipt.Taxes[item.vatGroup].gross.Add(lineTotal)
}

func (receipt *receipt) totalTaxes() {
	for i := range receipt.Taxes {
		tax := &receipt.Taxes[i]
		divisor := decimal.NewFromInt(1).Add(tax.Rate)
		tax.net = tax.gross.Div(divisor).Round(2)
		receipt.Subtotal = receipt.Subtotal.Add(tax.net)
		// The coupon scenario uses one VAT group. Its printed coupon is tax-inclusive.
		if i == 0 && receipt.DiscountTotal != nil {
			tax.gross = tax.gross.Sub(*receipt.DiscountTotal)
			tax.net = tax.gross.Div(divisor).Round(2)
		}
		tax.Amount = tax.gross.Sub(tax.net)
		receipt.TaxTotal = receipt.TaxTotal.Add(tax.Amount)
		receipt.Total = receipt.Total.Add(tax.gross)
	}
}
