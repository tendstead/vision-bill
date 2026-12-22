package store

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/tendstead/vision-bill/internal/domain"
)

func TestClassifyExtractedVATChecksEachRow(t *testing.T) {
	parsedRate := func(s string) *decimal.Decimal {
		d := decimal.RequireFromString(s)
		return &d
	}
	vat := "MwSt"
	taxes := []domain.TaxLine{
		{Name: vat, Rate: parsedRate("0.0700"), OriginalName: &vat},
		{Name: "Sales Tax", Rate: parsedRate("0.08")},
		{Name: vat, Rate: parsedRate("0.085"), OriginalName: &vat},
		{Name: vat, OriginalName: &vat, VATReview: "missing"},
	}
	known := []decimal.Decimal{*parsedRate("0.19"), *parsedRate("0.07")}
	rows, pending := classifyExtractedVAT(taxes[:2], known)
	if pending || rows[0].Name != "VAT 7%" || rows[1].Name != "Sales Tax" || rows[1].VATReview != "" {
		t.Fatalf("known VAT and other taxes should be accepted: %+v", rows)
	}
	rows, pending = classifyExtractedVAT(taxes, known)
	if !pending || rows[2].Name != "VAT 8.5%" || rows[2].VATReview != "unfamiliar" ||
		rows[3].VATReview != "missing" || rows[3].Rate != nil {
		t.Fatalf("every VAT row must be checked: %+v", rows)
	}
}

func TestRegistryEvidence(t *testing.T) {
	known := []decimal.Decimal{decimal.RequireFromString(".19"), decimal.RequireFromString(".07")}
	for _, tc := range []struct{ name, raw, kind string }{
		{"VAT", "19", "registered"}, {"MwSt. 7,00%", "", "pending"}, {"USt.", "0,19", "registered"},
		{"Mehrwertsteuer", "7%", "registered"}, {"Umsatzsteuer", "0.07", "registered"},
		{"VAT 17%", "0.19", "pending"}, {"VAT 19.7%", "", "pending"}, {"VAT", "1", "pending"},
		{"VAT", "20", "pending"}, {"VAT", "0.19001", "pending"}, {"Tax A", "19", "pending"}, {"B", "7", "pending"}, {"Sales Tax", "19", "other"},
	} {
		rate, raw, issue := domain.ExtractedTaxRate(tc.raw, tc.name)
		rows, _ := classifyExtractedVAT([]domain.TaxLine{{Name: tc.name, Rate: rate, ExtractedRate: raw, VATReview: issue}}, known)
		if rows[0].Kind != tc.kind {
			t.Errorf("%s %s: %+v", tc.name, tc.raw, rows[0])
		}
	}
}
