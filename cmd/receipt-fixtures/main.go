// receipt-fixtures generates synthetic inputs for local receipt extraction tests.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type caseManifest struct {
	Version        int            `json:"version"`
	Scenario       string         `json:"scenario"`
	Seed           uint64         `json:"seed"`
	PhotoSeed      *uint64        `json:"photo_seed,omitempty"`
	Photo          string         `json:"photo"`
	Rows           []printedRow   `json:"rows"`
	PhotoVariant   *photoVariant  `json:"photo_variant,omitempty"`
	PhotoViews     []photoVariant `json:"photo_views,omitempty"`
	PaperEffects   *paperEffects  `json:"paper_effects,omitempty"`
	DiagnosticOnly bool           `json:"diagnostic_only,omitempty"`
}

type batchManifest struct {
	Version          int      `json:"version"`
	Seed             uint64   `json:"seed"`
	Scenario         string   `json:"scenario"`
	Scenarios        []string `json:"scenarios,omitempty"`
	Count            int      `json:"count_per_scenario"`
	SameReceipt      bool     `json:"same_receipt"`
	Recipes          []string `json:"effect_recipes"`
	Background       string   `json:"background,omitempty"`
	BackgroundSHA256 string   `json:"background_sha256,omitempty"`
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "import" {
		if err := runImport(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	seed := flag.Uint64("seed", 42, "Seed for the receipt content")
	output := flag.String("out", "", "New directory for the generated batch")
	background := flag.String("background", "", "Optional PNG or JPEG background for a tilted photo")
	scenario := flag.String("scenario", "short-grocery", "Receipt type: short-grocery, dense-grocery, long-grocery, hardware, fuel, competing-totals, repeated-items, glare-recovered, glare-missing, mixed, or all")
	effects := flag.String("effects", "", "Photo effects separated by commas, or semicolon-separated variant recipes (none;coffee;random)")
	count := flag.Int("count", 0, "Number of variants (by default one per effect recipe)")
	sameReceipt := flag.Bool("same-receipt", false, "Keep the receipt and expected extraction fixed while varying the photos")
	flag.Parse()
	if *output == "" {
		fmt.Fprintln(os.Stderr, "Specify a new output directory with -out.")
		os.Exit(2)
	}
	if err := writeBatch(caseOptions{seed: *seed, output: *output, background: *background, scenario: *scenario, effects: *effects}, *count, *sameReceipt); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Generated receipt results (starting seed %d) in %s\n", *seed, *output)
}

type fixtureFile struct {
	name string
	data []byte
}

func pngFixture(name string, picture image.Image) (fixtureFile, error) {
	var buffer bytes.Buffer
	err := png.Encode(&buffer, picture)
	return fixtureFile{name, buffer.Bytes()}, err
}

type caseOptions struct {
	seed                                  uint64
	output, background, scenario, effects string
	photoSeed                             *uint64
	prefix                                string
	backdrop                              *backdrop
}

func writeBatch(opts caseOptions, count int, sameReceipt bool) error {
	recipes := strings.Split(opts.effects, ";")
	for i, recipe := range recipes {
		recipes[i] = strings.TrimSpace(recipe)
		if recipes[i] == "" {
			recipes[i] = "none"
		}
	}
	if count == 0 {
		count = len(recipes)
	}
	if count < 0 || uint64(count-1) > ^uint64(0)-opts.seed {
		return fmt.Errorf("count and starting seed exceed the supported range")
	}
	if sameReceipt && count > 1 && opts.background == "" {
		return fmt.Errorf("use -background to vary the photos of the same receipt")
	}
	if opts.scenario == "" {
		opts.scenario = "short-grocery"
	}
	manifest := batchManifest{Version: 1, Seed: opts.seed, Scenario: opts.scenario, Count: count, SameReceipt: sameReceipt, Recipes: recipes}
	if opts.scenario == "all" {
		if opts.background == "" {
			return fmt.Errorf("use -background to generate all scenarios, including overlapping photos")
		}
		manifest.Scenarios = append(append([]string(nil), scenarios...), "competing-totals", "repeated-items", "glare-recovered", "glare-missing")
	}
	if opts.background != "" {
		background, err := loadBackdrop(opts.background)
		if err != nil {
			return err
		}
		opts.backdrop = &background
		manifest.Background, manifest.BackgroundSHA256 = background.filename, background.checksum
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return writeOutput(opts.output, func() error {
		groups := manifest.Scenarios
		if len(groups) == 0 {
			groups = []string{opts.scenario}
		}
		for _, scenario := range groups {
			group := opts
			group.scenario = scenario
			if opts.scenario == "all" {
				group.output = filepath.Join(opts.output, scenario)
				if err := os.Mkdir(group.output, 0o755); err != nil {
					return err
				}
			}
			if err := writeNumberedCases(group, manifest); err != nil {
				return err
			}
		}
		return writeFiles(opts.output, []fixtureFile{{"results.json", append(encoded, '\n')}})
	})
}

func writeNumberedCases(opts caseOptions, batch batchManifest) error {
	digits := max(2, len(strconv.Itoa(batch.Count)))
	for i := range batch.Count {
		variant := opts
		variant.prefix = fmt.Sprintf("photo%0*d", digits, i+1)
		variant.effects = batch.Recipes[i%len(batch.Recipes)]
		if variant.effects == "none" {
			variant.effects = ""
		}
		seed := opts.seed + uint64(i)
		if batch.SameReceipt && i > 0 {
			variant.photoSeed = &seed
		} else {
			variant.seed = seed
		}
		files, err := buildCase(variant)
		if err != nil {
			return fmt.Errorf("%s %s: %w", opts.scenario, variant.prefix, err)
		}
		if err := writeFiles(opts.output, files); err != nil {
			return err
		}
	}
	return nil
}

func buildCase(opts caseOptions) ([]fixtureFile, error) {
	if opts.effects != "" && opts.background == "" {
		return nil, fmt.Errorf("photo effects require a background image")
	}
	scenario, receipt, store, err := chooseScenario(opts.seed, opts.scenario)
	if err != nil {
		return nil, err
	}
	glarePair := scenario == "glare-recovered" || scenario == "glare-missing"
	if glarePair && opts.background == "" {
		return nil, fmt.Errorf("%s needs -background to produce the two photo views", scenario)
	}
	photoSeed := opts.seed
	if opts.photoSeed != nil {
		photoSeed = *opts.photoSeed
	}
	enabled, err := effectSelection(photoSeed, opts.effects)
	if err != nil {
		return nil, err
	}
	photo, rows, err := renderClean(receiptLines(receipt, store), receipt.marks)
	if err != nil {
		return nil, err
	}
	manifest := caseManifest{Version: 1, Scenario: scenario, Seed: opts.seed, PhotoSeed: opts.photoSeed, Photo: "clean.png", Rows: rows,
		DiagnosticOnly: scenario == "glare-missing"}
	clean, err := pngFixture(manifest.Photo, photo)
	if err != nil {
		return nil, err
	}
	files := []fixtureFile{clean}
	if opts.background != "" {
		background := opts.backdrop
		if background == nil {
			loaded, err := loadBackdrop(opts.background)
			if err != nil {
				return nil, err
			}
			background = &loaded
		}
		manifest.PaperEffects = paperRecipe(photoSeed, enabled)
		paper, geometry := preparePaper(photo, rows, manifest.PaperEffects)
		shot := shotOptions{blur: enabled.blur, clutter: enabled.clutter, shapedPaper: enabled.fold || enabled.bend || enabled.tear}
		if scenario == "long-grocery" || scenario == "repeated-items" || glarePair {
			window, overlap := 30, 5
			if glarePair {
				window, overlap = 4, 2
				shot.glareRows = []int{3, 4}
				shot.glareBoth = manifest.DiagnosticOnly
			}
			photos, views, err := overlappingPhotos(paper, geometry, photoSeed, *background, shot, window, overlap)
			if err != nil {
				return nil, err
			}
			files = append(files, photos...)
			manifest.PhotoViews = views
		} else {
			picture, variant := renderOnBackground(paper, geometry, photoSeed, *background, shot)
			variantImage, err := pngFixture(variant.Photo, picture)
			if err != nil {
				return nil, err
			}
			files = append(files, variantImage)
			manifest.PhotoVariant = &variant
		}
	}
	if opts.prefix != "" {
		manifest.Photo = prefixedName(opts.prefix, manifest.Photo)
		if manifest.PhotoVariant != nil {
			manifest.PhotoVariant.Photo = prefixedName(opts.prefix, manifest.PhotoVariant.Photo)
		}
		for i := range manifest.PhotoViews {
			manifest.PhotoViews[i].Photo = prefixedName(opts.prefix, manifest.PhotoViews[i].Photo)
		}
		for i := range files {
			files[i].name = prefixedName(opts.prefix, files[i].name)
		}
	}
	expectedJSON, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return nil, err
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(files, fixtureFile{prefixedName(opts.prefix, "expected.json"), append(expectedJSON, '\n')},
		fixtureFile{prefixedName(opts.prefix, "manifest.json"), append(manifestJSON, '\n')}), nil
}

func prefixedName(prefix, name string) string {
	if prefix == "" {
		return name
	}
	if name == "handheld.png" {
		name = "01.png"
	}
	return prefix + "-" + strings.TrimPrefix(name, "photo-")
}

func writeOutput(output string, write func() error) error {
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(output, 0o755); err != nil {
		return err
	}
	if err := write(); err != nil {
		if cleanup := os.RemoveAll(output); cleanup != nil {
			return fmt.Errorf("%w (could not remove incomplete output: %v)", err, cleanup)
		}
		return err
	}
	return nil
}

func writeFiles(output string, files []fixtureFile) error {
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(output, file.name), file.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
