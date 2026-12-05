package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/tendstead/vision-bill/internal/domain"
)

func writeCase(opts caseOptions) error {
	files, err := buildCase(opts)
	if err != nil {
		return err
	}
	return writeOutput(opts.output, func() error { return writeFiles(opts.output, files) })
}

func TestGenerateShortReceiptIsReproducible(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
	for _, path := range []string{first, second} {
		if err := writeCase(caseOptions{seed: 42, output: path, background: ""}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"clean.png", "expected.json", "manifest.json"} {
		if !bytes.Equal(readFixture(t, first, name), readFixture(t, second, name)) {
			t.Errorf("different %s for the same seed", name)
		}
	}
	if err := writeCase(caseOptions{seed: 43, output: first, background: ""}); err == nil {
		t.Fatal("existing case should not be overwritten")
	}
	third := filepath.Join(root, "third")
	if err := writeCase(caseOptions{seed: 43, output: third, background: ""}); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(readFixture(t, first, "expected.json"), readFixture(t, third, "expected.json")) {
		t.Fatal("different seeds generated the same receipt")
	}
}

func TestGeneratedShortReceiptMatchesPrintedRows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "case")
	if err := writeCase(caseOptions{seed: 42, output: dir, background: ""}); err != nil {
		t.Fatal(err)
	}
	receipt, issues := domain.ParseReceipt(readFixture(t, dir, "expected.json"), domain.Options{})
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	var info caseManifest
	if err := json.Unmarshal(readFixture(t, dir, "manifest.json"), &info); err != nil {
		t.Fatal(err)
	}
	photo, err := png.DecodeConfig(bytes.NewReader(readFixture(t, dir, "clean.png")))
	if err != nil {
		t.Fatal(err)
	}
	if info.Seed != 42 || info.Photo != "clean.png" || len(info.Rows) != len(receipt.LineItems) {
		t.Fatalf("manifest does not match fixture: %+v", info)
	}
	total, taxes := decimal.Zero, decimal.Zero
	for i, item := range receipt.LineItems {
		row := info.Rows[i]
		if row.ID != i+1 || !strings.HasPrefix(row.Printed, item.Description+" ") ||
			!strings.Contains(row.Printed, strings.ReplaceAll(item.TotalPrice.StringFixed(2), ".", ",")) {
			t.Fatalf("printed row and reference disagree: %+v, %+v", row, item)
		}
		left, top, right, bottom := row.Bounds[0], row.Bounds[1], row.Bounds[2], row.Bounds[3]
		if left < 0 || top < 0 || right <= left || bottom <= top || right > photo.Width || bottom > photo.Height {
			t.Fatalf("row bounds outside image: %v", row.Bounds)
		}
		if !item.UnitPrice.Mul(item.Quantity).Equal(item.TotalPrice) {
			t.Fatalf("incorrect line total: %+v", item)
		}
		total = total.Add(item.TotalPrice)
	}
	for _, tax := range receipt.Taxes {
		taxes = taxes.Add(tax.Amount)
	}
	if len(receipt.LineItems) < 4 || receipt.LineItems[0].Description != "Hähnchen Nug" ||
		!total.Equal(receipt.Total) || !taxes.Equal(receipt.TaxTotal) || !receipt.Subtotal.Add(taxes).Equal(total) {
		t.Fatal("fixture labels or amounts do not reconcile")
	}
}

func TestBackgroundPhotoPreservesReceiptAndProjectsItsRows(t *testing.T) {
	root := t.TempDir()
	canvas := image.NewRGBA(image.Rect(0, 0, 500, 700))
	tabletop := color.RGBA{R: 80, G: 100, B: 110, A: 255}
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(tabletop), image.Point{}, draw.Src)
	var background bytes.Buffer
	if err := png.Encode(&background, canvas); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "table.png")
	if err := os.WriteFile(path, background.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	plain, first, second := filepath.Join(root, "plain"), filepath.Join(root, "first"), filepath.Join(root, "second")
	if err := writeCase(caseOptions{seed: 42, output: plain, background: ""}); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{first, second} {
		if err := writeCase(caseOptions{seed: 42, output: output, background: path}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"clean.png", "expected.json"} {
		if !bytes.Equal(readFixture(t, plain, name), readFixture(t, first, name)) {
			t.Fatalf("background changed %s", name)
		}
	}
	for _, name := range []string{"handheld.png", "manifest.json"} {
		if !bytes.Equal(readFixture(t, first, name), readFixture(t, second, name)) {
			t.Fatalf("background rendering changed %s for the same inputs", name)
		}
	}
	photo, err := png.Decode(bytes.NewReader(readFixture(t, first, "handheld.png")))
	if err != nil {
		t.Fatal(err)
	}
	if photo.Bounds() != canvas.Bounds() || color.RGBAModel.Convert(photo.At(0, 0)) != tabletop ||
		color.RGBAModel.Convert(photo.At(250, 350)) == tabletop {
		t.Fatal("photo should contain the intact tabletop and a receipt over it")
	}
	var info caseManifest
	if err := json.Unmarshal(readFixture(t, first, "manifest.json"), &info); err != nil {
		t.Fatal(err)
	}
	variant := info.PhotoVariant
	if variant == nil || variant.Background != "table.png" || len(variant.BackgroundSHA256) != 64 ||
		variant.TiltDegrees == 0 || len(variant.Rows) != len(info.Rows) {
		t.Fatalf("incomplete photo manifest: %+v", variant)
	}
	for i, row := range variant.Rows {
		if row.ID != info.Rows[i].ID || row.Corners[0][1] == row.Corners[1][1] {
			t.Fatalf("incorrect projected row: %+v", row)
		}
		for _, p := range row.Corners {
			if !image.Pt(p[0], p[1]).In(photo.Bounds()) {
				t.Fatalf("projected row is cropped: %+v", row)
			}
		}
	}
}

func readFixture(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPhotoEffectsKeepTheReferenceAndSeededPose(t *testing.T) {
	root := t.TempDir()
	background := "../../testdata/receipts/backgrounds/tabletop-map.png"
	for _, recipe := range []struct{ name, effects string }{
		{"plain", ""}, {"stained", "coffee,blur,tear,clutter"}, {"repeat", "coffee,blur,tear,clutter"}, {"folded", "fold"},
	} {
		options := caseOptions{seed: 42, output: filepath.Join(root, recipe.name), background: background, effects: recipe.effects}
		if err := writeCase(options); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"clean.png", "expected.json"} {
		for _, dir := range []string{"stained", "folded"} {
			if !bytes.Equal(readFixture(t, filepath.Join(root, "plain"), name), readFixture(t, filepath.Join(root, dir), name)) {
				t.Errorf("effects changed %s", name)
			}
		}
	}
	plain := decodeManifest(t, filepath.Join(root, "plain"))
	stained := decodeManifest(t, filepath.Join(root, "stained"))
	folded := decodeManifest(t, filepath.Join(root, "folded"))
	if stained.PhotoVariant.TiltDegrees != plain.PhotoVariant.TiltDegrees ||
		folded.PhotoVariant.TiltDegrees != plain.PhotoVariant.TiltDegrees {
		t.Fatal("an effect changed the seeded camera tilt")
	}
	if stained.PaperEffects.Coffee == nil || stained.PaperEffects.Tear == nil || stained.PhotoVariant.Blur == nil ||
		stained.PhotoVariant.Clutter == "" || folded.PaperEffects.Fold == nil {
		t.Fatal("manifest is missing the selected effects")
	}
	if folded.PhotoVariant.Rows[len(folded.Rows)-1].Corners == plain.PhotoVariant.Rows[len(plain.Rows)-1].Corners {
		t.Fatal("fold did not change the projected rows")
	}
	for _, name := range []string{"handheld.png", "manifest.json"} {
		first := readFixture(t, filepath.Join(root, "stained"), name)
		if !bytes.Equal(first, readFixture(t, filepath.Join(root, "repeat"), name)) {
			t.Errorf("effect output changed between reproductions of %s", name)
		}
		if bytes.Equal(first, readFixture(t, filepath.Join(root, "plain"), name)) {
			t.Errorf("effects had no visible result in %s", name)
		}
	}
}

func TestLongReceiptViewsCoverAllRowsWithOverlap(t *testing.T) {
	output := filepath.Join(t.TempDir(), "long")
	options := caseOptions{seed: 81, output: output, scenario: "long-grocery", effects: "bend", background: "../../testdata/receipts/backgrounds/tabletop-map.png"}
	if err := writeCase(options); err != nil {
		t.Fatal(err)
	}
	info := decodeManifest(t, output)
	receipt, issues := domain.ParseReceipt(readFixture(t, output, "expected.json"), domain.Options{})
	if len(issues) != 0 || len(receipt.LineItems) != 100 || len(info.Rows) != 100 || len(info.PhotoViews) != 4 {
		t.Fatalf("expected 100 valid rows and four photos, got %d rows, %d photos, %v", len(info.Rows), len(info.PhotoViews), issues)
	}
	seen := make(map[int]int)
	for _, view := range info.PhotoViews {
		config, err := png.DecodeConfig(bytes.NewReader(readFixture(t, output, view.Photo)))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range view.Rows {
			if row.Visibility == "" {
				seen[row.ID]++
				for _, point := range row.Corners {
					if !image.Pt(point[0], point[1]).In(image.Rect(0, 0, config.Width, config.Height)) {
						t.Fatalf("fully visible row %d extends beyond %s", row.ID, view.Photo)
					}
				}
			}
		}
	}
	for id := range 100 {
		if seen[id+1] == 0 {
			t.Fatalf("missing printed row %d", id+1)
		}
	}
	if seen[30] < 2 || info.Rows[29].Printed != info.Rows[30].Printed || info.Rows[29].ID == info.Rows[30].ID {
		t.Fatal("expected overlapping photos and two identical purchases with separate IDs")
	}
}

func TestVariedStoreLayoutsAndPrices(t *testing.T) {
	for _, scenario := range []string{"dense-grocery", "hardware", "fuel"} {
		t.Run(scenario, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "case")
			if err := writeCase(caseOptions{scenario: scenario, seed: 42, output: out}); err != nil {
				t.Fatal(err)
			}
			receipt, issues := domain.ParseReceipt(readFixture(t, out, "expected.json"), domain.Options{})
			if len(issues) != 0 {
				t.Fatal(issues)
			}
			manifest := decodeManifest(t, out)
			cfg, err := png.DecodeConfig(bytes.NewReader(readFixture(t, out, "clean.png")))
			if err != nil {
				t.Fatal(err)
			}
			total := decimal.Zero
			for i, row := range receipt.LineItems {
				if !row.Quantity.Mul(row.UnitPrice).Round(2).Equal(row.TotalPrice) || manifest.Rows[i].Bounds[2] > cfg.Width {
					t.Fatalf("row doesn't fit or reconcile: %+v", manifest.Rows[i])
				}
				total = total.Add(row.TotalPrice)
			}
			if !total.Equal(receipt.Total) || !receipt.Subtotal.Add(receipt.TaxTotal).Equal(total) {
				t.Fatal("receipt doesn't reconcile")
			}
			if scenario == "fuel" && (!strings.Contains(manifest.Rows[0].Printed, " L x ") || receipt.Category != "fuel") {
				t.Fatal("fuel did not print a per-litre line")
			}
			if scenario == "dense-grocery" {
				tall, small := manifest.Rows[0].Bounds, manifest.Rows[3].Bounds
				if small[3]-small[1] >= tall[3]-tall[1] {
					t.Fatal("dense layout did not use a smaller font and line height")
				}
			}
		})
	}
}

func TestSmallRowsKeepTheRegularPriceColumn(t *testing.T) {
	receipt, store := shortGrocery(42)
	line := receiptLines(receipt, store)[8]
	small := line
	small.small = true
	picture, rows, err := renderClean([]printedLine{line, small}, false)
	if err != nil {
		t.Fatal(err)
	}
	lastPricePixel := func(row printedRow) int {
		for x := 610; x >= 380; x-- {
			for y := row.Bounds[1]; y < row.Bounds[3]; y++ {
				red, _, _, _ := picture.At(x, y).RGBA()
				if red < 0x8000 {
					return x
				}
			}
		}
		return -1
	}
	regular, tiny := lastPricePixel(rows[0]), lastPricePixel(rows[1])
	if regular < 0 || tiny < regular-2 || tiny > regular+2 {
		t.Fatalf("regular price ends at x=%d, small price at x=%d", regular, tiny)
	}
}

func decodeManifest(t *testing.T, output string) caseManifest {
	t.Helper()
	var info caseManifest
	if err := json.Unmarshal(readFixture(t, output, "manifest.json"), &info); err != nil {
		t.Fatal(err)
	}
	return info
}

func TestCompetingTotalsKeepCouponSeparateFromPurchases(t *testing.T) {
	output := filepath.Join(t.TempDir(), "totals")
	if err := writeCase(caseOptions{scenario: "competing-totals", seed: 42, output: output}); err != nil {
		t.Fatal(err)
	}
	result, issues := domain.ParseReceipt(readFixture(t, output, "expected.json"), domain.Options{})
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	if len(result.LineItems) != 3 || !result.Total.Equal(decimal.New(1380, -2)) || !result.DiscountTotal.Equal(decimal.New(250, -2)) {
		t.Fatalf("expected three purchases, €2.50 coupon and €13.80 paid: %+v", result)
	}
	_, value, store, err := chooseScenario(42, "competing-totals")
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, line := range receiptLines(value, store) {
		text.WriteString(strings.Join(strings.Fields(line.text), " ") + "\n")
	}
	for _, want := range []string{"ZWISCHENSUMME EUR 16,30", "COUPON EUR -2,50", "SUMME EUR 13,80", "BAR EUR 15,00", "RÜCKGELD EUR 1,20"} {
		if !strings.Contains(text.String(), want+"\n") {
			t.Errorf("missing printed amount %q", want)
		}
	}
}

func TestGlareCompanionOnlyChangesSecondPhoto(t *testing.T) {
	root := t.TempDir()
	for _, scenario := range []string{"glare-recovered", "glare-missing"} {
		if err := writeCase(caseOptions{seed: 42, scenario: scenario, output: filepath.Join(root, scenario),
			background: "../../testdata/receipts/backgrounds/tabletop-map.png"}); err != nil {
			t.Fatal(err)
		}
	}
	recovered, missing := filepath.Join(root, "glare-recovered"), filepath.Join(root, "glare-missing")
	for _, name := range []string{"clean.png", "expected.json", "photo-01.png"} {
		if !bytes.Equal(readFixture(t, recovered, name), readFixture(t, missing, name)) {
			t.Fatalf("paired cases unexpectedly differ in %s", name)
		}
	}
	if bytes.Equal(readFixture(t, recovered, "photo-02.png"), readFixture(t, missing, "photo-02.png")) {
		t.Fatal("companion needs glare in its second photo")
	}
	good, bad := decodeManifest(t, recovered), decodeManifest(t, missing)
	if len(good.PhotoViews) != 2 || len(bad.PhotoViews) != 2 || good.DiagnosticOnly || !bad.DiagnosticOnly {
		t.Fatal("wrong pair or diagnostic designation")
	}
	for _, view := range []photoVariant{good.PhotoViews[0], bad.PhotoViews[0], bad.PhotoViews[1]} {
		if !slices.Equal(view.GlareRows, []int{3, 4}) {
			t.Fatalf("glare should conceal both prices: %+v", view.GlareRows)
		}
	}
	if len(good.PhotoViews[1].GlareRows) != 0 {
		t.Fatal("second recovery photo must show both prices")
	}
}

func TestNumberedBatchCanKeepReceiptWhileVaryingPhotos(t *testing.T) {
	output := filepath.Join(t.TempDir(), "short-grocery")
	opts := caseOptions{seed: 42, scenario: "short-grocery", output: output,
		background: "../../testdata/receipts/backgrounds/tabletop-map.png", effects: "none;coffee"}
	if err := writeBatch(opts, 0, true); err != nil {
		t.Fatal(err)
	}
	var recipe batchManifest
	if err := json.Unmarshal(readFixture(t, output, "results.json"), &recipe); err != nil {
		t.Fatal(err)
	}
	if recipe.Seed != 42 || recipe.Count != 2 || !recipe.SameReceipt || !slices.Equal(recipe.Recipes, []string{"none", "coffee"}) ||
		len(recipe.BackgroundSHA256) != 64 {
		t.Fatalf("results manifest does not describe the batch: %+v", recipe)
	}
	replay := opts
	replay.output = filepath.Join(filepath.Dir(output), "repeat")
	if err := writeBatch(replay, 0, true); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(output)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !bytes.Equal(readFixture(t, output, entry.Name()), readFixture(t, replay.output, entry.Name())) {
			t.Errorf("same batch seed did not reproduce %s", entry.Name())
		}
	}
	for _, suffix := range []string{"-clean.png", "-expected.json"} {
		if !bytes.Equal(readFixture(t, output, "photo01"+suffix), readFixture(t, output, "photo02"+suffix)) {
			t.Errorf("same-receipt batch changed %s", suffix)
		}
	}
	if bytes.Equal(readFixture(t, output, "photo01-01.png"), readFixture(t, output, "photo02-01.png")) {
		t.Fatal("same receipt should have two different photos")
	}
	var later caseManifest
	if err := json.Unmarshal(readFixture(t, output, "photo02-manifest.json"), &later); err != nil {
		t.Fatal(err)
	}
	if later.Seed != 42 || later.PhotoSeed == nil || *later.PhotoSeed != 43 || later.PaperEffects.Coffee == nil {
		t.Fatalf("manifest does not preserve receipt and photo settings: %+v", later)
	}
	selected, err := loadImportCase(filepath.Join(output, "photo02-manifest.json"), false)
	if err != nil || len(selected.photoPaths) != 1 || filepath.Base(selected.photoPaths[0]) != "photo02-01.png" ||
		!bytes.Equal(selected.reference, readFixture(t, output, "photo02-expected.json")) {
		t.Fatalf("import did not select the specified bundle: %+v, %v", selected, err)
	}
}
