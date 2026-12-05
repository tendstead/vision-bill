# Synthetic receipt generator

## Architecture decision

Use a small Go command that creates fictional receipt cases from local catalogs, renders them, and writes the expected extraction. Give stains, folds, camera pose, blur, and other effects small functions with typed parameters. Keep their order explicit. There is no need for dynamic plugins, a universal effect interface, or a full 3D renderer.

A flat list of pixel filters would work for stains and noise, but would lose the relationship between text and paper during geometry changes. Keep the receipt and its printed row bounds in paper coordinates. Apply the fold and camera pose through one shared projection so each image and its visibility data agree.

## Data flow

1. **Generate a receipt.** Select a store profile, products, prices, dates, and layout from a seeded catalog. Give each printed row an ID. Keep the printed label separate from the catalog name. The reference expects `Hähnchen Nug` if that is what the paper says. Compute amounts with the project's decimal conventions. Distinguish printed values, values that can be derived, and missing values.
2. **Lay out and render the paper.** Measure and place text using a known font. Record the bounds of each printed row. Grocery, hardware, and fuel profiles select different headers, units, labels, and footer blocks. Support varied row heights, type sizes, rules, wrapped descriptions, category headings, and realistic distractors such as ads, loyalty notices, VAT blocks, and decorative codes.
3. **Make photo views.** Start each view from the same paper. Select a crop and apply its camera pose, background, and configured effects. A short receipt can have a clean view and a handheld view. A long receipt can have several independently tilted photos with controlled overlap. An overlapped printed row keeps its ID. Two legitimately identical purchases have separate IDs.
4. **Write a case bundle.** Each case contains its photo files, `expected.json` in Vision Bill's receipt shape, and a manifest. Record the seed, exact rendering settings, photo order, and row coverage. Keep the full receipt truth independent of each photo's visible evidence. Cases with genuinely missing values are useful diagnostic cases and should be identified separately from the standard accuracy set.

## Effect boundaries and order

| Stage | First effects | Responsibility |
| --- | --- | --- |
| Paper surface | Coffee stain, faint print | Change the paper's color or contrast in paper coordinates. A stain stays in the same place across photos of the same receipt. |
| Paper shape | Torn edge, one fold or bend | Change the paper outline or shape and expose the underlying table where paper is missing. Transform row bounds alongside the paper. |
| Camera and scene | Tilt, perspective, crop, backdrop | Project the paper into the photo and composite it with a contact shadow. Use the same projection to find visible and clipped rows. Each photo has its own pose. |
| Capture | Focus falloff, cast shadow, compression | Apply changes to the composed photo. A focus gradient can follow the projected table edge or the camera's focus region. |

Start the fold model with a single crosswise bend. A sharp bend creates a crease. A smooth bend can drape the bottom over a table edge. Use a simple mesh shared by the paper and its row bounds. Accurate tear and crop masks can mark missing evidence. Blur and stains should remain difficulty annotations until their effect on legibility can be judged reliably.

## Reproducibility

Accept a seed, a scenario or weighted mix, and a case count. A scenario can require a particular combination, such as a dense 100-item receipt with three overlapping photos. Otherwise, use the seed to select effects and their parameters. Store the resolved recipe and its version in the manifest along with the seed. Derive separate random streams for content, layout, each photo, and each effect from stable keys. Adding a coffee stain must not change the merchant, item prices, or another photo's tilt.

Use generated fixtures for exploration and keep a small fixed set of seeds for before-and-after comparisons. If a render changes after a generator, font, or background update, keep the old comparison inputs or report the new generator version. Do not silently use two different images under the same benchmark case identity.

## Local import and benchmarking

Keep generation offline. Add an explicit import command that previews the target, receipt count, and photo groups. Use the normal authenticated API to submit all photos of a receipt in order, await the extraction, apply the expected values, and verify the receipt. Preserve the first extraction for diagnosis before applying the reference. Record the imported receipt IDs so a benchmark can select exactly that corpus and rerun over the same inputs.

Normal uploads can start the configured model. The first importer should disclose this and run against a local test instance. Check how the API represents an upload for which extraction never creates a receipt. A separate seed path would be needed if those cases must enter the built-in benchmark without a successful initial extraction. Keep the core benchmark in Vision Bill. Use browser E2E for a few upload, review, and recovery flows.

## Build sequence and status

1. The short grocery generator emits a clean PNG and validates against the receipt schema and exact totals in tests.
2. The photo renderer uses the [tabletop background](backgrounds/tabletop-map.png), seeded tilt and contact shadow, and an optional coffee ring with its own seed stream.
3. Implemented the fold, bend, edge tear, row visibility, and localized blur. Compression and field-level visibility for non-item text such as totals are future effects and annotations.
4. Added dense, 100-item overlap, hardware, and fuel cases. Tests verify the overlap IDs, the preserved row coverage, and the catalog totals.
5. The local importer can preview the request, upload the case, preserve the first extraction, and apply and verify the reference. Tests exercise that sequence with a simulated API. Verification against a disposable Vision Bill instance with a configured extractor is pending.
