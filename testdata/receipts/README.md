# Synthetic receipts for model testing

Generate fictional receipts, photos, and expected extractions for a local Vision Bill test instance. The repository includes a reusable background. Generated images and their results stay local.

## Generate a clean receipt

Seed `42` generates a short grocery receipt with the printed abbreviation `Hähnchen Nug`. The manifest records each item row's bounds in pixels in left, top, right, bottom order, with the origin at the top left.

From the repository root, generate a fresh case into a new directory:

```bash
go run ./cmd/receipt-fixtures -seed 42 -out /tmp/vision-bill-receipts
```

Use a different seed and output directory for another short receipt. Generation is local and does not upload files or run a model.

## Generate a batch from one seed

`results.json` at the output root records the master seed, scenario, variant count, effect recipes, and background fingerprint. Reuse those inputs and the same generator version to reproduce the batch. The example command generates two variants per scenario from master seed `42`.

```bash
go run ./cmd/receipt-fixtures -seed 42 -scenario all -same-receipt \
  -background testdata/receipts/backgrounds/tabletop-map.png \
  -effects 'none;coffee,bend,blur,clutter' -out testdata/receipts/generated
```

`-scenario all` creates a folder for each scenario. Choose one scenario to write its results directly in the output directory. `-same-receipt` keeps the printed receipt and expected JSON fixed within each scenario while varying the camera and effects. Omit it to generate different receipts. Use `-count` to repeat or cycle the supplied effect recipes. Without `-count`, each semicolon-separated recipe gets one variant.

Each variant shares a prefix, such as `photo01-clean.png`, `photo01-expected.json`, and `photo01-manifest.json`. Its captured views are `photo01-01.png`, `photo01-02.png`, and so on. The next variant starts with `photo02`.

## Backgrounds for generated receipts

[Tabletop and folded map](backgrounds/tabletop-map.png) is a reusable backdrop with room for a thermal receipt. Pass a PNG or JPEG with `-background` to generate an additional photo with seeded tilt and a contact shadow:

```bash
go run ./cmd/receipt-fixtures -seed 42 \
  -background testdata/receipts/backgrounds/tabletop-map.png \
  -out /tmp/vision-bill-receipt-42-tabletop
```

Upload the generated `photo01-01.png` or `photo01-clean.png` as separate test cases and compare both against the same expected JSON. The manifest records the background filename and SHA-256, the placement and tilt, and the transformed row corners in clockwise order from the top left. The clean image and its row bounds are preserved.

## Scenario library

| Fixture | What to look for |
| --- | --- |
| Damaged short receipt | Coffee ring, crease, torn edge, localized blur, and a readable label outside the paper. Use for missing-evidence diagnostics when the tear removes a printed value. |
| Dense supermarket receipt | Department headings, pairs of tiny rows, mixed VAT, a legal notice, and decorative codes. |
| 100-item supermarket receipt | Four overlapping photos per variant. The manifest lists their order, crop bounds and source row IDs. Repeated purchases have separate IDs, and a printed row in two views keeps its ID. |
| Hardware store receipt | Abbreviated product names, sizes, quantities, and a promotion with a price. |
| Fuel receipt | Pump number, decimal litres, per-litre price, shop item, and debit-card payment. |

Each variant includes its own expected JSON. Use `-scenario mixed` to let the seed choose a receipt type. For photo effects, pass any combination of `coffee`, `tear`, `blur`, `clutter`, and either `fold` or `bend`. `clutter` places seeded readable text on the background. `-effects random` chooses a combination from the seed. The manifest records the effect parameters. Where a tear or crop hides part of a printed row, the photo marks its visibility separately from the expected receipt. Stains and blur change photo difficulty without declaring text missing.

```bash
go run ./cmd/receipt-fixtures -seed 81 -scenario long-grocery \
  -background testdata/receipts/backgrounds/tabletop-map.png \
  -effects coffee,bend,blur -out /tmp/vision-bill-long-81
```

## Targeted extraction checks

| Fixture | Pass criteria |
| --- | --- |
| Competing totals | Extract **€13.80 paid**, from a €16.30 gross subtotal and one €2.50 coupon. Keep €15.00 tendered and €1.20 change out of `total`. Expect three purchase rows and a separate `discount_total`. The reference records the pre-coupon net subtotal and the VAT charged after the tax-inclusive coupon. |
| Repeated items | Two overlapping photos of 45 rows: 20 drinks, each followed by its own deposit row, plus a product bought twice. Every printed row is a purchase. Count missing and extra rows; the photo overlap must not remove real repeats. |
| Glare recovery | Upload both together. Recover the exact two prices for rows 3 and 4 from the clearer photo and retain each of the six purchases once. |
| Glare missing | Both photos hide the same two prices. The remaining information gives their combined value, but cannot distinguish their individual prices. Check for an explicit failure, uncertainty, or a request for review. A specific unsupported price is an invented value, even if it happens to match the reference. |

Record an incorrect final total, invented prices, and missing or duplicated rows separately from the benchmark's aggregate score. The missing-glare manifest has `diagnostic_only` set. Keep it separate from exact-price accuracy runs. Vision Bill currently requires numeric line-item prices for a complete receipt, so the diagnostic also tests how the extraction pipeline handles missing evidence.

## Import into a local test instance

Pass the chosen variant's manifest to preview the target and photo order. The importer selects that variant's captured views and combines overlapping photos into one upload. Add `-clean` to upload the clean image instead. A directory can be supplied directly when it contains exactly one manifest.

```bash
go run ./cmd/receipt-fixtures import -case testdata/receipts/generated/long-grocery/photo02-manifest.json
```

Set `VB_USERNAME` and `VB_PASSWORD` for the test account and add `-apply` when you intend to invoke the instance's configured model. Use `-url` for a test instance on a different address. The importer saves the first extraction to a private temporary record, applies the selected variant's expected JSON, and verifies the receipt. It prints the receipt ID for selecting in the existing benchmark. If extraction fails to create a receipt, check the reported image ID in the test instance before trying another upload.

See the [generator design](generator-design.md) for seeded rendering, photo effects, and local benchmark import.
