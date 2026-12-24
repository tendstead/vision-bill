package benchmark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/store"
)

// The rerun/compare design (parent/comparison columns, a run that reuses the
// frozen inputs of another run) follows the paired-comparison ideas of PR #16
// by David Hupperich (comparison_id / comparison_arm naming).

// ExperimentOverride holds the experiment options a rerun changes; absent
// fields keep the value of the parent run.
type ExperimentOverride struct {
	Pipeline              *string
	Temperature           *float64
	Think                 *bool
	ThinkSet              bool // an explicit null clears the parent's override
	IncludeClassification *bool
	NumbersOnly           *bool
	AllowOCRFallback      *bool
	ProviderOptions       map[string]any
	ProviderOptionsSet    bool            // replaces the parent's options; null or {} clears them
	Scoring               *ScoringOptions // replaces the parent's selection; an empty one checks every field
}

// Apply returns base with the overrides applied.
func (o ExperimentOverride) Apply(base ExperimentOptions) ExperimentOptions {
	if o.Pipeline != nil {
		base.Pipeline = *o.Pipeline
	}
	if o.Temperature != nil {
		base.Temperature = o.Temperature
	}
	if o.ThinkSet {
		base.Think = o.Think
	}
	if o.IncludeClassification != nil {
		base.IncludeClassification = *o.IncludeClassification
	}
	if o.NumbersOnly != nil {
		base.NumbersOnly = *o.NumbersOnly
	}
	if o.AllowOCRFallback != nil {
		base.AllowOCRFallback = *o.AllowOCRFallback
	}
	if o.ProviderOptionsSet {
		base.ProviderOptions = o.ProviderOptions
	}
	if o.Scoring != nil {
		base.Scoring = *o.Scoring
	}
	return base
}

// RerunRequest is a validated rerun request.
type RerunRequest struct {
	ModelIDs   []string // empty: the parent's models
	Experiment ExperimentOverride
	Label      *string
}

// RerunChange reports a receipt whose live state differs from the frozen
// inputs the rerun reuses.
type RerunChange struct {
	ReceiptID string `json:"receipt_id"`
	Change    string `json:"change"` // deleted, unverified, expected_changed, image_changed, image_missing
	Detail    string `json:"detail"`
}

// RerunResult is the new run plus what changed since the parent was created.
type RerunResult struct {
	domain.BenchmarkRun
	Changes []RerunChange `json:"changes"`
}

// Rerun queues a new run that reuses the frozen receipt set and expected
// values of the parent (so the comparison stays fair) with optional
// overrides. Receipts that were deleted since are left out, changed ones are
// kept; both are reported in Changes.
func (s *Service) Rerun(ctx context.Context, parentID string, req RerunRequest) (*RerunResult, error) {
	st := s.Store()
	parent, err := st.BenchmarkRun(ctx, parentID)
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, ErrRunNotFound
	}
	raw, err := st.BenchmarkManifest(ctx, parentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, userErr("This run has no frozen inputs and cannot be rerun")
	}
	m, err := parseManifest(raw)
	if err != nil {
		return nil, err
	}
	options, err := s.prepareOptions(req.Experiment.Apply(m.Options))
	if err != nil {
		return nil, err
	}
	requested := req.ModelIDs
	if len(requested) == 0 {
		requested = parent.ModelIDs
	}
	selected, available, err := s.resolveModels(ctx, requested)
	if err != nil {
		return nil, err
	}
	settings, err := st.BenchmarkSettings(ctx, parentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}

	changes := []RerunChange{}
	var inputs []manifestInput
	var expected []*domain.Receipt
	var receiptIDs []string
	for _, in := range m.Inputs {
		frozen, issues := domain.ParseReceipt(in.Expected, domain.Options{})
		if issues != nil {
			return nil, userErr("Frozen expected receipt is invalid: %s", issues.Error())
		}
		d, err := st.ReceiptForBenchmark(ctx, in.ReceiptID)
		if err != nil {
			return nil, err
		}
		if d == nil {
			changes = append(changes, RerunChange{in.ReceiptID, "deleted", "The receipt no longer exists and is left out of the rerun"})
			continue
		}
		if !d.Receipt.Verified {
			changes = append(changes, RerunChange{in.ReceiptID, "unverified", "The receipt is no longer verified; the frozen expected values are still used"})
		}
		if live, err := expectedFromDetails(d); err != nil || DatasetFingerprint([]*domain.Receipt{live}) != DatasetFingerprint([]*domain.Receipt{frozen}) {
			changes = append(changes, RerunChange{in.ReceiptID, "expected_changed", "The receipt was edited after the parent run; the frozen expected values are still used"})
		}
		for _, img := range in.Images {
			sum, err := fileSHA256(img.Path)
			switch {
			case err != nil:
				changes = append(changes, RerunChange{in.ReceiptID, "image_missing", "A frozen photo is unavailable; its tasks will fail"})
			case sum != img.SHA256:
				changes = append(changes, RerunChange{in.ReceiptID, "image_changed", "A frozen photo changed; its tasks will fail"})
			}
		}
		inputs = append(inputs, in)
		expected = append(expected, frozen)
		receiptIDs = append(receiptIDs, in.ReceiptID)
	}
	if len(receiptIDs) == 0 {
		return nil, userErr("None of the receipts of the parent run exist any more")
	}
	run, err := s.queueRun(ctx, st, queueParams{
		Options: options, Selected: selected, Available: available, ReceiptIDs: receiptIDs, Inputs: inputs, Expected: expected,
		Settings: settings, Label: req.Label, Parent: &parent.ID,
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}
	return &RerunResult{BenchmarkRun: *run, Changes: changes}, nil
}

// ── compare ──────────────────────────────────────────────────────────────

// CompareReason explains why runs are not directly comparable.
type CompareReason struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	RunIDs  []string `json:"run_ids"`
	ModelID *string  `json:"model_id,omitempty"`
}

// Comparability is the result of the strict comparison rule: same frozen
// receipts and photos, consistent model digests, same prompt and schema,
// same scoring version and same council policy.
type Comparability struct {
	Comparable bool            `json:"comparable"`
	Reasons    []CompareReason `json:"reasons"`
}

// CompareDelta is a run/model aggregate against the same model in the baseline run.
type CompareDelta struct {
	ModelID          string   `json:"model_id"`
	AverageScore     *float64 `json:"average_score"`
	AverageLatencyMS *float64 `json:"average_latency_ms"`
	Failed           *int     `json:"failed"`
}

// CompareRun is one run in a comparison.
type CompareRun struct {
	Run           domain.BenchmarkRun       `json:"run"`
	BaselineRunID *string                   `json:"baseline_run_id"`
	ModelDigests  map[string]*string        `json:"model_digests"`
	Summaries     []domain.BenchmarkSummary `json:"summaries"`
	Deltas        []CompareDelta            `json:"deltas"`
}

// CompareCell is one model's outcome for one receipt in one run.
type CompareCell struct {
	RunID        string         `json:"run_id"`
	ModelID      string         `json:"model_id"`
	ModelDigest  *string        `json:"model_digest"`
	Success      bool           `json:"success"`
	Score        *float64       `json:"score"`
	Scores       map[string]any `json:"scores"`
	ScoreDelta   *float64       `json:"score_delta"`
	LatencyMS    *float64       `json:"latency_ms"`
	LoadMS       *float64       `json:"load_ms"`       // model load time, when the server reports it
	GenerationMS *float64       `json:"generation_ms"` // prompt evaluation plus generation, when reported
	Attempts     int            `json:"attempts"`
	Error        *string        `json:"error"`
	// ErrorKind classifies a failure: timeout, unreadable, context_too_small,
	// invalid_response, inputs_changed, missing or error. Null for successful cells.
	ErrorKind *string `json:"error_kind"`
}

// CompareReceipt lists the cells of every run for one receipt.
type CompareReceipt struct {
	ReceiptID string `json:"receipt_id"`
	// Exists is false when the receipt was deleted since the run; ImageID
	// (for thumbnails) is null then, or when the receipt has no image.
	Exists  bool          `json:"exists"`
	ImageID *string       `json:"image_id"`
	Cells   []CompareCell `json:"cells"`
}

// VariedField is a setting that differs between the compared runs.
type VariedField struct {
	Field  string         `json:"field"`
	Values map[string]any `json:"values"` // run id -> value
}

// CompareResult is the response of the compare endpoint.
type CompareResult struct {
	BaselineRunID string           `json:"baseline_run_id"`
	Comparable    Comparability    `json:"comparable"`
	Varied        []VariedField    `json:"varied"`
	Runs          []CompareRun     `json:"runs"`
	Receipts      []CompareReceipt `json:"receipts"`
}

type compareInput struct {
	run      domain.BenchmarkRun
	settings store.BenchmarkRunSettings
	digests  map[string]*string
	manifest *manifest
	sums     []domain.BenchmarkSummary
	cells    map[string]store.BenchmarkCell // model\x00receipt
}

func cellKey(model, receipt string) string { return model + "\x00" + receipt }

func digestValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Compare lines up two or more runs. The first run is the baseline unless a
// run's parent is part of the comparison; then the parent is its baseline.
// With scoring, every run is scored again by that selection; nothing is stored.
func (s *Service) Compare(ctx context.Context, ids []string, scoring *ScoringOptions) (*CompareResult, error) {
	st := s.Store()
	ins := make([]*compareInput, 0, len(ids))
	byID := map[string]*compareInput{}
	for _, id := range ids {
		in, err := loadCompareInput(ctx, st, id, true, scoring)
		if err != nil {
			return nil, err
		}
		ins = append(ins, in)
		byID[id] = in
	}
	baselineOf := func(in *compareInput) *compareInput {
		if p := in.run.ParentRunID; p != nil && *p != in.run.ID {
			if b := byID[*p]; b != nil {
				return b
			}
		}
		if in == ins[0] {
			return nil
		}
		return ins[0]
	}

	out := &CompareResult{BaselineRunID: ins[0].run.ID, Comparable: s.comparability(ins, baselineOf), Varied: variedFields(ins)}
	for _, in := range ins {
		cr := CompareRun{Run: in.run, ModelDigests: in.digests, Summaries: in.sums, Deltas: []CompareDelta{}}
		if b := baselineOf(in); b != nil {
			cr.BaselineRunID = &b.run.ID
			base := map[string]domain.BenchmarkSummary{}
			for _, bs := range b.sums {
				base[bs.ModelID] = bs
			}
			for _, sm := range in.sums {
				bs, ok := base[sm.ModelID]
				if !ok {
					continue
				}
				d := CompareDelta{ModelID: sm.ModelID}
				if sm.Missing == 0 && bs.Missing == 0 {
					failed := sm.Failed - bs.Failed
					d.Failed = &failed
				}
				d.AverageScore = diffPtr(sm.AverageScore, bs.AverageScore)
				d.AverageLatencyMS = diffPtr(sm.AverageLatencyMS, bs.AverageLatencyMS)
				cr.Deltas = append(cr.Deltas, d)
			}
		}
		out.Runs = append(out.Runs, cr)
	}

	var order []string
	seen := map[string]bool{}
	for _, in := range ins {
		for _, r := range in.run.ReceiptIDs {
			if !seen[r] {
				seen[r] = true
				order = append(order, r)
			}
		}
	}
	out.Receipts = []CompareReceipt{}
	images, err := st.ReceiptImageIDs(ctx, order)
	if err != nil {
		return nil, err
	}
	for _, rid := range order {
		image, exists := images[rid]
		row := CompareReceipt{ReceiptID: rid, Exists: exists, ImageID: image, Cells: []CompareCell{}}
		for _, in := range ins {
			for _, model := range in.run.ModelIDs {
				c, ok := in.cells[cellKey(model, rid)]
				if !ok {
					continue
				}
				cell := CompareCell{RunID: in.run.ID, ModelID: model, ModelDigest: in.digests[model], Success: c.Success, Scores: c.Scores,
					LatencyMS: c.ElapsedMS, LoadMS: c.LoadMS, GenerationMS: c.GenMS, Attempts: max(c.Calls, 1), Error: c.Error}
				if c.ErrorKind != nil {
					cell.ErrorKind = c.ErrorKind
					if *c.ErrorKind == "missing" {
						cell.Attempts = 0
					}
				} else if !c.Success {
					k := FailureKind(deref(c.Error))
					cell.ErrorKind = &k
				}
				if v, ok := c.Scores["normalized"].(float64); ok && c.Success {
					cell.Score = &v
				}
				if b := baselineOf(in); b != nil {
					if bc, ok := b.cells[cellKey(model, rid)]; ok && bc.Success {
						if bv, ok := bc.Scores["normalized"].(float64); ok {
							cell.ScoreDelta = diffPtr(cell.Score, &bv)
						}
					}
				}
				row.Cells = append(row.Cells, cell)
			}
		}
		out.Receipts = append(out.Receipts, row)
	}
	return out, nil
}

func diffPtr(a, b *float64) *float64 {
	if a == nil || b == nil {
		return nil
	}
	d := *a - *b
	return &d
}

func sameFrozenDataset(a, b *compareInput) bool {
	if a.manifest == nil || b.manifest == nil {
		return a.run.DatasetFingerprint == b.run.DatasetFingerprint
	}
	if len(a.manifest.Inputs) != len(b.manifest.Inputs) {
		return false
	}
	byReceipt := make(map[string]manifestInput, len(a.manifest.Inputs))
	for _, in := range a.manifest.Inputs {
		byReceipt[in.ReceiptID] = in
	}
	for _, in := range b.manifest.Inputs {
		other, ok := byReceipt[in.ReceiptID]
		if !ok || len(in.Images) != len(other.Images) {
			return false
		}
		delete(byReceipt, in.ReceiptID)
		for i, img := range in.Images {
			if img.SHA256 == "" || img.SHA256 != other.Images[i].SHA256 {
				return false
			}
		}
		if !bytes.Equal(in.Expected, other.Expected) {
			expected, issues := domain.ParseReceipt(in.Expected, domain.Options{})
			otherExpected, otherIssues := domain.ParseReceipt(other.Expected, domain.Options{})
			if issues != nil || otherIssues != nil ||
				DatasetFingerprint([]*domain.Receipt{expected}) != DatasetFingerprint([]*domain.Receipt{otherExpected}) {
				return false
			}
		}
	}
	return true
}

func sameModelEndpoint(a, b *manifest) bool {
	return a != nil && b != nil && a.Provider == b.Provider &&
		digestValue(a.EndpointFingerprint) != "" && digestValue(a.EndpointFingerprint) == digestValue(b.EndpointFingerprint)
}

func (s *Service) comparability(ins []*compareInput, baselineOf func(*compareInput) *compareInput) Comparability {
	type key struct{ code, model string }
	reasons := map[key]*CompareReason{}
	var keys []key
	add := func(code, model, msg, runID string) {
		k := key{code, model}
		r := reasons[k]
		if r == nil {
			r = &CompareReason{Code: code, Message: msg, RunIDs: []string{}}
			if model != "" {
				m := model
				r.ModelID = &m
			}
			reasons[k] = r
			keys = append(keys, k)
		}
		if !contains(r.RunIDs, runID) {
			r.RunIDs = append(r.RunIDs, runID)
		}
	}
	for _, in := range ins {
		id := in.run.ID
		switch in.run.Status {
		case "stopped":
			add("run_stopped", "", "The run was stopped; its results are partial", id)
		case "completed":
		default:
			add("run_incomplete", "", "The run has not finished; its results are partial", id)
		}
		if in.manifest == nil {
			add("legacy_run", "", "The run predates frozen inputs: no stored per-receipt results and no prompt/schema record", id)
		}
		b := baselineOf(in)
		if b == nil {
			continue
		}
		if !sameFrozenDataset(in, b) {
			add("dataset_changed", "", "The frozen receipt set, expected values or ordered photos differ", id)
		}
		if in.run.ScoringVersion != b.run.ScoringVersion {
			add("scoring_changed", "", "The scoring version differs", id)
		}
		if in.manifest != nil && b.manifest != nil && !in.manifest.Options.Scoring.equal(b.manifest.Options.Scoring) {
			add("scored_fields_changed", "", "The runs check different fields, so their scores do not measure the same", id)
		}
		if in.settings.Policy != b.settings.Policy || in.settings.ApplyFlags != b.settings.ApplyFlags ||
			digestValue(in.settings.AbsoluteThreshold) != digestValue(b.settings.AbsoluteThreshold) ||
			digestValue(in.settings.RelativeThreshold) != digestValue(b.settings.RelativeThreshold) {
			add("council_policy_changed", "", "The council policy differs", id)
		}
		if in.run.PromptVersion != b.run.PromptVersion {
			add("prompt_changed", "", "The prompt version differs", id)
		} else if in.manifest != nil && b.manifest != nil {
			if in.manifest.Options.NumbersOnly != b.manifest.Options.NumbersOnly {
				add("prompt_variant_changed", "", "The extraction modes use different prompts and validation schemas. Compare numeric and merchant accuracy where available", id)
				continue
			}
			for k, h := range in.manifest.PromptHashes {
				if bh, ok := b.manifest.PromptHashes[k]; ok && bh != h {
					add("prompt_changed", "", "The extraction prompt differs (different instructions or category list)", id)
					break
				}
			}
			if in.manifest.ValidationSchemaSHA != b.manifest.ValidationSchemaSHA {
				add("schema_changed", "", "The receipt validation schema differs", id)
			}
		}
	}
	// A shared model may be absent from the selected baseline. Check it
	// wherever it occurs, independently of the baseline used for deltas.
	for i, in := range ins {
		for _, earlier := range ins[:i] {
			for _, model := range in.run.ModelIDs {
				if !contains(earlier.run.ModelIDs, model) {
					continue
				}
				d, other := digestValue(in.digests[model]), digestValue(earlier.digests[model])
				switch {
				case d != "" && other != "":
					if d != other {
						add("model_digest_changed", model, "The model digest differs between selected runs", in.run.ID)
					}
				case d != other || !sameModelEndpoint(in.manifest, earlier.manifest):
					add("model_digest_unverified", model, "The stored digests do not establish that these runs used the same model version", in.run.ID)
				}
			}
		}
	}
	res := Comparability{Comparable: len(keys) == 0, Reasons: []CompareReason{}}
	for _, k := range keys {
		res.Reasons = append(res.Reasons, *reasons[k])
	}
	return res
}

// variedFields lists the settings that are not identical across the runs; they
// are what the comparison measures, not a reason for incomparability.
func variedFields(ins []*compareInput) []VariedField {
	fields := []string{"label", "pipeline", "temperature", "think", "include_classification", "numbers_only", "scoring", "provider_options", "provider", "endpoint_fingerprint"}
	values := func(in *compareInput) map[string]any {
		v := map[string]any{"label": in.run.Label}
		if m := in.manifest; m != nil {
			if m.Options.Pipeline != "ocr" {
				v["pipeline"] = m.Options.Pipeline
			}
			v["temperature"], v["think"] = m.Options.Temperature, m.Options.Think
			v["include_classification"] = m.Options.IncludeClassification
			v["numbers_only"] = m.Options.NumbersOnly
			v["scoring"] = m.Options.Scoring
			if len(m.Options.ProviderOptions) > 0 {
				v["provider_options"] = m.Options.ProviderOptions
			}
			v["provider"], v["endpoint_fingerprint"] = m.Provider, m.EndpointFingerprint
		}
		return v
	}
	per := make([]map[string]any, len(ins))
	for i, in := range ins {
		// Normalise through JSON so pointers compare by value.
		b, _ := json.Marshal(values(in))
		_ = json.Unmarshal(b, &per[i])
	}
	out := []VariedField{}
	for _, f := range fields {
		differs := false
		for i := 1; i < len(ins); i++ {
			if !reflect.DeepEqual(per[i][f], per[0][f]) {
				differs = true
			}
		}
		if !differs {
			continue
		}
		vf := VariedField{Field: f, Values: map[string]any{}}
		for i, in := range ins {
			vf.Values[in.run.ID] = per[i][f]
		}
		out = append(out, vf)
	}
	return out
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// FailureKind classifies a stored failure message for display: timeout,
// unreadable, context_too_small, invalid_response, inputs_changed or error.
func FailureKind(msg string) string {
	switch {
	case strings.HasPrefix(msg, "TimeoutError"), strings.HasPrefix(msg, "AnalysisTimeoutError"):
		return "timeout"
	case strings.HasPrefix(msg, "UnreadableReceiptError"):
		return "unreadable"
	case strings.Contains(msg, "exceed_context_size"), strings.Contains(msg, "exceeds the available context size"),
		strings.Contains(strings.ToLower(msg), "context length exceeded"), strings.Contains(strings.ToLower(msg), "context window"):
		return "context_too_small"
	case strings.Contains(msg, "Failed to get a valid response"), strings.Contains(msg, "returned a message indicating it cannot process images"):
		return "invalid_response"
	case strings.Contains(msg, "changed since run creation"), strings.Contains(msg, "changed since the run"),
		strings.Contains(msg, "create a new run"), strings.Contains(msg, "absent from the frozen"):
		return "inputs_changed"
	}
	return "error"
}

func loadCompareInput(ctx context.Context, st *store.Store, id string, withCells bool, scoring *ScoringOptions) (*compareInput, error) {
	run, err := st.BenchmarkRun(ctx, id)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, fmt.Errorf("%w: %s", ErrRunNotFound, id)
	}
	in := &compareInput{run: *run, cells: map[string]store.BenchmarkCell{}}
	if in.settings, err = st.BenchmarkSettings(ctx, id); err != nil {
		return nil, err
	}
	if in.digests, _, err = st.BenchmarkMeta(ctx, id); err != nil {
		return nil, err
	}
	raw, err := st.BenchmarkManifest(ctx, id)
	if err != nil {
		return nil, err
	}
	if raw != nil {
		if in.manifest, err = parseManifest(raw); err != nil {
			return nil, err
		}
		if scoring != nil {
			in.manifest.Options.Scoring = *scoring
		}
	}
	if in.sums, err = st.BenchmarkSummaries(ctx, id); err != nil {
		return nil, err
	}
	hideFocusedOverallSummaries(run, in.sums)
	if withCells {
		cells, err := st.BenchmarkCells(ctx, id, scoring != nil)
		if err != nil {
			return nil, err
		}
		if scoring != nil {
			for _, c := range cells {
				in.cells[cellKey(c.ModelID, c.ReceiptID)] = c
			}
			in.rescoreCells()
			return in, nil
		}
		var own ScoringOptions
		if in.manifest != nil {
			own = in.manifest.Options.Scoring
		}
		for _, c := range cells {
			if scores := storedNumericScores(c.Snapshots, own); scores != nil {
				if c.Scores == nil {
					c.Scores = scores
				} else {
					for metric, score := range scores {
						c.Scores[metric] = score
					}
				}
				c.Snapshots = nil
			}
			in.cells[cellKey(c.ModelID, c.ReceiptID)] = c
		}
	}
	return in, nil
}

// Candidate tells whether another run can be selected next to a main run.
type Candidate struct {
	RunID string `json:"run_id"`
	// Comparable uses the strict rule. Selectable allows certain differences
	// that are meaningful to compare, including a model update.
	Comparable bool            `json:"comparable"`
	Selectable bool            `json:"selectable"`
	Reasons    []CompareReason `json:"reasons"`
}

// nonBlocking reasons keep a run selectable; they are still reported.
var nonBlocking = map[string]bool{
	"model_digest_changed":    true,
	"model_digest_unverified": true,
	"prompt_variant_changed":  true,
}

// CompareCandidates evaluates every other run against the main run, with the
// same rule and scoring the compare endpoint uses.
func (s *Service) CompareCandidates(ctx context.Context, mainID string, scoring *ScoringOptions) ([]Candidate, error) {
	st := s.Store()
	base, err := loadCompareInput(ctx, st, mainID, false, scoring)
	if err != nil {
		return nil, err
	}
	runs, err := st.BenchmarkRuns(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := []Candidate{}
	for _, r := range runs {
		if r.ID == mainID {
			continue
		}
		in, err := loadCompareInput(ctx, st, r.ID, false, scoring)
		if errors.Is(err, ErrRunNotFound) || errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		verdict := s.comparability([]*compareInput{base, in}, func(x *compareInput) *compareInput {
			if x == in {
				return base
			}
			return nil
		})
		c := Candidate{RunID: r.ID, Comparable: verdict.Comparable, Selectable: true, Reasons: []CompareReason{}}
		for _, reason := range verdict.Reasons {
			if !contains(reason.RunIDs, r.ID) {
				continue // a problem of the main run alone does not block others
			}
			c.Reasons = append(c.Reasons, reason)
			if !nonBlocking[reason.Code] {
				c.Selectable = false
			}
		}
		c.Comparable = len(c.Reasons) == 0
		out = append(out, c)
	}
	return out, nil
}
