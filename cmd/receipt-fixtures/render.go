package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"

	"github.com/shopspring/decimal"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type printedLine struct {
	text     string
	itemID   int
	centered bool
	small    bool
	item     itemColumns
}

type itemColumns struct{ label, total, vat string }

const itemLabelWidth, itemTotalWidth = 25, 7

type printedRow struct {
	ID      int    `json:"id"`
	Printed string `json:"printed"`
	Bounds  [4]int `json:"bounds_px"`
}

func receiptLines(receipt receipt, store storeProfile) []printedLine {
	rule := strings.Repeat("-", 35)
	lines := []printedLine{
		{text: receipt.MerchantName, centered: true},
		{text: store.street, centered: true}, {text: store.city, centered: true},
		{text: store.hours, centered: true}, {},
		{text: "KASSENBON", centered: true},
		{text: receipt.printedDate + "  " + receipt.Time, centered: true},
		{text: rule},
	}
	previousSection := ""
	for i, row := range receipt.LineItems {
		if row.section != previousSection {
			lines = append(lines, printedLine{text: rule, small: true}, printedLine{text: row.section})
			previousSection = row.section
		}
		label := row.Description
		if row.Quantity != "1" || row.unit != "" {
			quantity := strings.Replace(row.Quantity.String(), ".", ",", 1)
			label = fmt.Sprintf("%s %s%s x %s", label, quantity, row.unit, printedMoney(row.UnitPrice))
		}
		item := itemColumns{label, printedMoney(row.TotalPrice), string(rune('A' + row.vatGroup))}
		text := fmt.Sprintf("%-*s %*s %s", itemLabelWidth, item.label, itemTotalWidth, item.total, item.vat)
		lines = append(lines, printedLine{text: text, itemID: i + 1, small: row.small, item: item})
	}
	lines = append(lines, printedLine{text: rule})
	if receipt.DiscountTotal != nil {
		lines = append(lines,
			printedLine{text: fmt.Sprintf("%-26s%9s", "ZWISCHENSUMME EUR", printedMoney(receipt.Total.Add(*receipt.DiscountTotal)))},
			printedLine{text: fmt.Sprintf("%-26s%9s", "COUPON EUR", printedMoney(receipt.DiscountTotal.Neg()))})
	}
	lines = append(lines, printedLine{text: fmt.Sprintf("%-26s%9s", "SUMME EUR", printedMoney(receipt.Total))})
	if receipt.PaymentMethod == "cash" {
		five := decimal.NewFromInt(5)
		tender := receipt.Total.Div(five).Ceil().Mul(five)
		lines = append(lines, printedLine{text: fmt.Sprintf("%-26s%9s", "BAR EUR", printedMoney(tender))},
			printedLine{text: fmt.Sprintf("%-26s%9s", "RÜCKGELD EUR", printedMoney(tender.Sub(receipt.Total)))})
	} else {
		lines = append(lines, printedLine{text: fmt.Sprintf("%-26s%9s", "GIROCARD EUR", printedMoney(receipt.Total))})
	}
	for _, notice := range receipt.notice {
		lines = append(lines, printedLine{text: notice, small: true})
	}
	lines = append(lines, printedLine{text: rule}, printedLine{text: "MWST         NETTO   STEUER  BRUTTO"})
	for i, tax := range receipt.Taxes {
		label := fmt.Sprintf("%c %s%%", 'A'+i, tax.Rate.Shift(2).StringFixed(0))
		text := fmt.Sprintf("%-10s %7s %8s %7s", label, printedMoney(tax.net), printedMoney(tax.Amount), printedMoney(tax.gross))
		lines = append(lines, printedLine{text: text})
	}
	ad := receipt.footerAd
	if ad == "" {
		ad = "NÄCHSTE WOCHE: TEE-AKTION"
	}
	return append(lines, printedLine{text: rule}, printedLine{text: ad},
		printedLine{text: "Kein Gutschein. Nur Werbung."})
}

func printedMoney(amount decimal.Decimal) string {
	return strings.Replace(amount.StringFixed(2), ".", ",", 1)
}

func renderClean(lines []printedLine, marks bool) (image.Image, []printedRow, error) {
	const width, margin, spacing, smallSpacing = 720, 48, 41, 28
	typeface, err := opentype.Parse(gomono.TTF)
	if err != nil {
		return nil, nil, err
	}
	face, err := opentype.NewFace(typeface, &opentype.FaceOptions{Size: 28, DPI: 72})
	if err != nil {
		return nil, nil, err
	}
	defer face.Close()
	smallFace, err := opentype.NewFace(typeface, &opentype.FaceOptions{Size: 20, DPI: 72})
	if err != nil {
		return nil, nil, err
	}
	defer smallFace.Close()
	height := margin * 2
	for _, line := range lines {
		if line.small {
			height += smallSpacing
		} else {
			height += spacing
		}
	}
	if marks {
		height += 100
	}
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{R: 253, G: 250, B: 242, A: 255}), image.Point{}, draw.Src)
	pen := font.Drawer{Dst: canvas, Src: image.NewUniform(color.Gray{Y: 28}), Face: face}
	priceRight := fixed.I(margin) + font.MeasureString(face, strings.Repeat(" ", itemLabelWidth+1+itemTotalWidth))
	vatLeft := priceRight + font.MeasureString(face, " ")
	var rows []printedRow
	top := margin
	for _, line := range lines {
		pen.Face = face
		step := spacing
		if line.small {
			pen.Face = smallFace
			step = smallSpacing
		}
		advance := pen.MeasureString(line.text).Ceil()
		x := margin
		if line.centered {
			x = (width - advance) / 2
		}
		y := top + pen.Face.Metrics().Ascent.Ceil()
		pen.Dot = fixed.P(x, y)
		if line.small && line.itemID != 0 {
			pen.DrawString(line.item.label)
			pen.Dot.X = priceRight - pen.MeasureString(line.item.total)
			pen.DrawString(line.item.total)
			pen.Dot.X = vatLeft
			pen.DrawString(line.item.vat)
			advance = pen.Dot.X.Ceil() - x
		} else {
			pen.DrawString(line.text)
		}
		if line.itemID != 0 {
			rows = append(rows, printedRow{line.itemID, line.text, [4]int{x, top, x + advance, top + step}})
		}
		top += step
	}
	if marks {
		printDecorativeCodes(canvas, top+15, pen.Src)
	}
	return canvas, rows, nil
}

func printDecorativeCodes(canvas *image.RGBA, top int, ink image.Image) {
	// Decorative patterns have no data payload, start/stop markers, or QR finder squares.
	x := 65
	for i := range 43 {
		width := 1 + (i*7+i/3)%5
		draw.Draw(canvas, image.Rect(x, top+9, x+width, top+69), ink, image.Point{}, draw.Src)
		x += width + 2 + i%3
	}
	for y := range 17 {
		for x := range 17 {
			if (x*29+y*17+x*y*3)%17 < 7 {
				left, upper := 470+x*4, top+y*4
				draw.Draw(canvas, image.Rect(left, upper, left+4, upper+4), ink, image.Point{}, draw.Src)
			}
		}
	}
}
