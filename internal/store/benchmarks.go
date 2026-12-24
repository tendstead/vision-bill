package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/ids"
)

// NewBenchmarkRun holds the values of a run to create.
type NewBenchmarkRun struct {
	ModelIDs          []string
	ReceiptIDs        []string
	Fingerprint       string
	ModelDigests      map[string]*string
	TimeoutSeconds    int
	Policy            string
	AbsoluteThreshold *string
	RelativeThreshold *string
	ApplyFlags        bool
	PromptVersion     string
	ScoringVersion    string
	Manifest          json.RawMessage // nil for legacy runs
	ParentRunID       *string
	Label             *string
	ComparisonID      *string
	ComparisonArm     *string
	VariantIndex      *int
}

const runCols = `id::text, status, model_ids, receipt_ids, dataset_fingerprint, prompt_version, scoring_version,
	council_policy, apply_council_flags, created_at, completed_at, experiment_manifest,
	parent_run_id::text, label, comparison_id::text, comparison_arm, variant_index,
	benchmark_id::text, model_digests`

func scanRun(row pgx.Row) (*domain.BenchmarkRun, error) {
	var r domain.BenchmarkRun
	var models, receipts, manifest, digests []byte
	var created time.Time
	var completed *time.Time
	if err := row.Scan(&r.ID, &r.Status, &models, &receipts, &r.DatasetFingerprint, &r.PromptVersion, &r.ScoringVersion,
		&r.CouncilPolicy, &r.ApplyCouncilFlags, &created, &completed, &manifest,
		&r.ParentRunID, &r.Label, &r.ComparisonID, &r.ComparisonArm, &r.VariantIndex,
		&r.BenchmarkID, &digests); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(models, &r.ModelIDs); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(receipts, &r.ReceiptIDs); err != nil {
		return nil, err
	}
	r.ModelDigests = map[string]*string{}
	if string(digests) != "null" {
		if err := json.Unmarshal(digests, &r.ModelDigests); err != nil {
			return nil, err
		}
	}
	r.CreatedAt = domain.Timestamp{Time: created}
	r.CompletedAt = ts(completed)
	if len(manifest) > 0 && string(manifest) != "null" {
		var m map[string]any
		if err := json.Unmarshal(manifest, &m); err != nil {
			return nil, err
		}
		delete(m, "inputs")
		delete(m, "tags")
		delete(m, "ocr_fingerprint")
		if options, ok := m["options"].(map[string]any); ok {
			delete(options, "allow_ocr_fallback")
			if options["pipeline"] == "ocr" {
				delete(options, "pipeline")
			}
		}
		r.Experiment = m
	}
	return &r, nil
}

// CreateBenchmarkRun inserts one run with its tasks and summaries atomically.
func (s *Store) CreateBenchmarkRun(ctx context.Context, n NewBenchmarkRun) (*domain.BenchmarkRun, error) {
	runs, err := s.CreateBenchmarkRuns(ctx, []NewBenchmarkRun{n})
	if err != nil {
		return nil, err
	}
	return &runs[0], nil
}

// CreateBenchmarkRuns inserts several runs (a sweep) in one transaction so a
// sweep is either fully queued or not at all.
func (s *Store) CreateBenchmarkRuns(ctx context.Context, news []NewBenchmarkRun) ([]domain.BenchmarkRun, error) {
	out := []domain.BenchmarkRun{}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		for _, n := range news {
			r, err := insertBenchmarkRun(ctx, tx, n)
			if err != nil {
				return err
			}
			out = append(out, *r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func insertBenchmarkRun(ctx context.Context, tx pgx.Tx, n NewBenchmarkRun) (*domain.BenchmarkRun, error) {
	// A rerun joins the benchmark of its parent, and the arms of a sweep share one.
	id := ids.UUID()
	benchmarkID := id
	if n.ComparisonID != nil {
		benchmarkID = *n.ComparisonID
	}
	if n.ParentRunID != nil {
		err := tx.QueryRow(ctx, `SELECT benchmark_id::text FROM benchmark_runs WHERE id=$1::uuid FOR KEY SHARE`, *n.ParentRunID).Scan(&benchmarkID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
	}
	models, _ := json.Marshal(n.ModelIDs)
	receipts, _ := json.Marshal(n.ReceiptIDs)
	digests, _ := json.Marshal(n.ModelDigests)
	var manifest *string
	if n.Manifest != nil {
		m := string(n.Manifest)
		manifest = &m
	}
	if _, err := tx.Exec(ctx, `INSERT INTO benchmark_runs
		(id, model_ids, receipt_ids, dataset_fingerprint, model_digests, request_timeout_seconds, council_policy,
		 council_absolute_threshold, council_relative_threshold, apply_council_flags, prompt_version, scoring_version, experiment_manifest,
		 parent_run_id, label, comparison_id, comparison_arm, variant_index, benchmark_id)
		VALUES ($1::uuid,$2::jsonb,$3::jsonb,$4,$5::jsonb,$6,$7,$8::numeric,$9::numeric,$10,$11,$12,$13::jsonb,
		        $14::uuid,$15,$16::uuid,$17,$18,$19::uuid)`,
		id, string(models), string(receipts), n.Fingerprint, string(digests), n.TimeoutSeconds, n.Policy,
		n.AbsoluteThreshold, n.RelativeThreshold, n.ApplyFlags, n.PromptVersion, n.ScoringVersion, manifest,
		n.ParentRunID, n.Label, n.ComparisonID, n.ComparisonArm, n.VariantIndex, benchmarkID); err != nil {
		return nil, err
	}
	for _, m := range n.ModelIDs {
		for _, r := range n.ReceiptIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO benchmark_tasks (run_id, model_id, receipt_id) VALUES ($1::uuid,$2,$3::uuid)`, id, m, r); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO benchmark_summaries (run_id, model_id, model_digest) VALUES ($1::uuid,$2,$3)`, id, m, n.ModelDigests[m]); err != nil {
			return nil, err
		}
	}
	return scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM benchmark_runs WHERE id = $1::uuid`, id))
}

// BenchmarkRun returns one run, or nil.
func (s *Store) BenchmarkRun(ctx context.Context, id string) (*domain.BenchmarkRun, error) {
	return scanRun(s.Pool.QueryRow(ctx, `SELECT `+runCols+` FROM benchmark_runs WHERE id = $1::uuid`, id))
}

// ErrBenchmarkRunState reports an action that the current run state does not allow.
var ErrBenchmarkRunState = errors.New("action is unavailable for the current benchmark status")

// ChangeBenchmarkRun changes the state and invalidates affected leases together.
func (s *Store) ChangeBenchmarkRun(ctx context.Context, id, action string) (*domain.BenchmarkRun, error) {
	var run *domain.BenchmarkRun
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		current, err := scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM benchmark_runs WHERE id=$1::uuid FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if current == nil {
			return ErrNotFound
		}
		active := current.Status == "queued" || current.Status == "running"
		next, allowed := "", false
		switch action {
		case "pause":
			next, allowed = "paused", active
		case "resume":
			next, allowed = "queued", current.Status == "paused"
		case "stop":
			next, allowed = "stopped", active || current.Status == "paused"
		}
		if next == current.Status {
			run = current
			return nil
		}
		if !allowed {
			return ErrBenchmarkRunState
		}
		switch next {
		case "paused":
			_, err = tx.Exec(ctx, `UPDATE benchmark_tasks SET status='queued', started_at=NULL, leased_until=NULL,
				retry_at=NULL, last_error=NULL WHERE run_id=$1::uuid AND status='running'`, id)
		case "stopped":
			_, err = tx.Exec(ctx, `DELETE FROM benchmark_tasks WHERE run_id=$1::uuid`, id)
		}
		if err != nil {
			return err
		}
		run, err = scanRun(tx.QueryRow(ctx, `UPDATE benchmark_runs SET status=$2::varchar,
			completed_at=CASE WHEN $2::varchar='stopped' THEN now() ELSE completed_at END WHERE id=$1::uuid RETURNING `+runCols, id, next))
		return err
	})
	return run, err
}

// DeleteBenchmarkRun removes the run, its tasks, and its stored results.
func (s *Store) DeleteBenchmarkRun(ctx context.Context, id string) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM benchmark_runs WHERE id=$1::uuid`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// BenchmarkRuns lists runs, newest first, optionally only one comparison group.
func (s *Store) BenchmarkRuns(ctx context.Context, comparisonID *string) ([]domain.BenchmarkRun, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+runCols+` FROM benchmark_runs WHERE ($1::uuid IS NULL OR comparison_id = $1::uuid)
		ORDER BY created_at DESC, variant_index DESC NULLS LAST, id DESC`, comparisonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BenchmarkRun{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// BenchmarkMeta returns the recorded model digests and request timeout.
func (s *Store) BenchmarkMeta(ctx context.Context, id string) (digests map[string]*string, timeoutSeconds int, err error) {
	var raw []byte
	if err = s.Pool.QueryRow(ctx, `SELECT model_digests, request_timeout_seconds FROM benchmark_runs WHERE id = $1::uuid`, id).Scan(&raw, &timeoutSeconds); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = ErrNotFound
		}
		return nil, 0, err
	}
	digests = map[string]*string{}
	if len(raw) > 0 {
		err = json.Unmarshal(raw, &digests)
	}
	return digests, timeoutSeconds, err
}

// BenchmarkManifest returns the frozen inputs of a run, or nil for legacy runs.
func (s *Store) BenchmarkManifest(ctx context.Context, id string) (json.RawMessage, error) {
	var raw []byte
	if err := s.Pool.QueryRow(ctx, `SELECT experiment_manifest FROM benchmark_runs WHERE id = $1::uuid`, id).Scan(&raw); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	return raw, nil
}

// TaskCounts reports the queue state of a run.
func (s *Store) TaskCounts(ctx context.Context, id string) (queued, running, waiting, retrying, terminal int, err error) {
	rows, err := s.Pool.Query(ctx, `SELECT status, count(*)::int FROM benchmark_tasks WHERE run_id = $1::uuid GROUP BY status`, id)
	if err != nil {
		return
	}
	for rows.Next() {
		var status string
		var n int
		if err = rows.Scan(&status, &n); err != nil {
			rows.Close()
			return
		}
		switch status {
		case "queued":
			queued = n
		case "running":
			running = n
		case "waiting_for_model":
			waiting = n
		case "retrying":
			retrying = n
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return
	}
	err = s.Pool.QueryRow(ctx, `SELECT COALESCE(sum(completed), 0)::int FROM benchmark_summaries WHERE run_id = $1::uuid`, id).Scan(&terminal)
	return
}

// BenchmarkSummaries returns the per-model aggregates of a run.
func (s *Store) BenchmarkSummaries(ctx context.Context, id string) ([]domain.BenchmarkSummary, error) {
	rows, err := s.Pool.Query(ctx, `SELECT model_id, model_digest, completed, succeeded, failed, missing, total_score, total_confidence,
		total_attempts, total_latency_ms, council_candidates, council_findings
		FROM benchmark_summaries WHERE run_id = $1::uuid ORDER BY model_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BenchmarkSummary{}
	for rows.Next() {
		var m domain.BenchmarkSummary
		var score, conf, latency float64
		var attempts int
		if err := rows.Scan(&m.ModelID, &m.ModelDigest, &m.Completed, &m.Succeeded, &m.Failed, &m.Missing, &score, &conf, &attempts, &latency, &m.CouncilCandidates, &m.CouncilFindings); err != nil {
			return nil, err
		}
		if m.Succeeded > 0 {
			a, b := score/float64(m.Succeeded), conf/float64(m.Succeeded)
			m.AverageScore, m.AverageConfidence = &a, &b
		}
		if evaluated := m.Completed - m.Missing; evaluated > 0 {
			a, b := float64(attempts)/float64(evaluated), latency/float64(evaluated)
			m.AverageAttempts, m.AverageLatencyMS = &a, &b
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// BenchmarkTask is a leased unit of work.
type BenchmarkTask struct {
	RunID, ModelID, ReceiptID string
	Attempts                  int // attempts before this lease
	MissingChecks             int
}

// BenchmarkLeaseActive checks that the worker still owns this exact task lease.
func (s *Store) BenchmarkLeaseActive(ctx context.Context, task BenchmarkTask) (bool, error) {
	var active bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM benchmark_tasks
		WHERE run_id=$1::uuid AND model_id=$2 AND receipt_id=$3::uuid AND status='running' AND attempts=$4)`,
		task.RunID, task.ModelID, task.ReceiptID, task.Attempts+1).Scan(&active)
	return active, err
}

// LeaseBenchmarkTask claims the next runnable task for six minutes.
func (s *Store) LeaseBenchmarkTask(ctx context.Context, now time.Time) (*BenchmarkTask, error) {
	var t *BenchmarkTask
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var task BenchmarkTask
		// Model-major order: a comparison group (a sweep; a plain run is its own
		// group) first-come-first-served, then models in the order they were
		// requested, then the variants of a sweep, then receipts. The inference
		// server therefore loads each model once per group instead of swapping
		// models for every receipt.
		const activeLease = `SELECT 1 FROM benchmark_tasks active
			WHERE active.run_id=t.run_id AND active.model_id=t.model_id AND active.status='running' AND active.leased_until >= $1`
		err := tx.QueryRow(ctx, `SELECT t.run_id::text, t.model_id, t.receipt_id::text, t.attempts
			FROM benchmark_tasks t JOIN benchmark_runs r ON r.id = t.run_id
			JOIN benchmark_summaries m ON m.run_id = t.run_id AND m.model_id = t.model_id
			WHERE r.status IN ('queued','running')
			   AND ((t.status IN ('queued','retrying','waiting_for_model') AND (t.retry_at IS NULL OR t.retry_at <= $1))
			   OR (t.status = 'running' AND t.leased_until < $1))
			   AND NOT EXISTS (`+activeLease+`)
			ORDER BY (SELECT min(g.created_at) FROM benchmark_runs g WHERE COALESCE(g.comparison_id, g.id) = COALESCE(r.comparison_id, r.id)),
			         COALESCE(r.comparison_id, r.id),
			         (SELECT e.pos FROM jsonb_array_elements_text(r.model_ids) WITH ORDINALITY AS e(v, pos) WHERE e.v = t.model_id),
			         COALESCE(r.variant_index, 0), r.created_at, t.run_id,
			         t.receipt_id
			FOR UPDATE OF r, t, m SKIP LOCKED LIMIT 1`, now).Scan(&task.RunID, &task.ModelID, &task.ReceiptID, &task.Attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Recheck after locking the model row: the selection's snapshot could
		// predate a concurrent worker's committed lease on a different receipt.
		tag, err := tx.Exec(ctx, `UPDATE benchmark_tasks t SET status='running', attempts=attempts+1, started_at=$1, leased_until=$2
			WHERE t.run_id=$3::uuid AND t.model_id=$4 AND t.receipt_id=$5::uuid
			AND NOT EXISTS (`+activeLease+`)`, now, now.Add(6*time.Minute), task.RunID, task.ModelID, task.ReceiptID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT missing_checks FROM benchmark_summaries WHERE run_id=$1::uuid AND model_id=$2`,
			task.RunID, task.ModelID).Scan(&task.MissingChecks); err != nil {
			return err
		}
		t = &task
		return nil
	})
	return t, err
}

// RetryBenchmarkTask releases a task for a later attempt with capped backoff.
func (s *Store) RetryBenchmarkTask(ctx context.Context, t BenchmarkTask, now time.Time, reason string) error {
	if r := []rune(reason); len(r) > 500 {
		reason = string(r[:500])
	}
	exp := t.Attempts
	if exp < 0 {
		exp = 0
	}
	delay := 300
	if exp < 6 {
		delay = min(5*(1<<exp), 300)
	}
	_, err := s.Pool.Exec(ctx, `UPDATE benchmark_tasks SET status='retrying', leased_until=NULL, retry_at=$1, last_error=NULLIF($2, '')
		WHERE run_id=$3::uuid AND model_id=$4 AND receipt_id=$5::uuid AND status='running' AND attempts=$6`,
		now.Add(time.Duration(delay)*time.Second), reason, t.RunID, t.ModelID, t.ReceiptID, t.Attempts+1)
	return err
}

// RecordBenchmarkModelMissing backs off all of a model's pending work together.
// The third confirmed miss converts its remaining tasks into skipped results.
func (s *Store) RecordBenchmarkModelMissing(ctx context.Context, t BenchmarkTask, now time.Time, reason string) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockBenchmarkRun(ctx, tx, t.RunID); err != nil {
			return err
		}
		var valid bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM benchmark_tasks
			WHERE run_id=$1::uuid AND model_id=$2 AND receipt_id=$3::uuid AND status='running' AND attempts=$4 FOR UPDATE)`,
			t.RunID, t.ModelID, t.ReceiptID, t.Attempts+1).Scan(&valid)
		if err != nil || !valid {
			return err
		}
		var checks int
		if err := tx.QueryRow(ctx, `UPDATE benchmark_summaries SET missing_checks=missing_checks+1
			WHERE run_id=$1::uuid AND model_id=$2 RETURNING missing_checks`, t.RunID, t.ModelID).Scan(&checks); err != nil {
			return err
		}
		const maxChecks = 3
		if checks < maxChecks {
			retryAt := now.Add(time.Duration(5<<(checks-1)) * time.Second)
			message := fmt.Sprintf("%s (check %d of %d)", reason, checks, maxChecks)
			_, err := tx.Exec(ctx, `UPDATE benchmark_tasks SET status='waiting_for_model', leased_until=NULL, retry_at=$3, last_error=$4
				WHERE run_id=$1::uuid AND model_id=$2 AND (status <> 'running' OR receipt_id=$5::uuid)`,
				t.RunID, t.ModelID, retryAt, message, t.ReceiptID)
			return err
		}
		message := fmt.Sprintf("%s after %d checks. Remaining receipts were skipped.", reason, maxChecks)
		if _, err := tx.Exec(ctx, `WITH removed AS (
				DELETE FROM benchmark_tasks WHERE run_id=$1::uuid AND model_id=$2 RETURNING receipt_id
			), saved AS (
				INSERT INTO benchmark_results (run_id, model_id, receipt_id, success, payload)
				SELECT $1::uuid, $2, receipt_id, false, jsonb_build_object('error_kind', 'missing', 'error', $3::text)
				FROM removed
			)
			UPDATE benchmark_summaries SET completed=completed+(SELECT count(*) FROM removed),
				missing=missing+(SELECT count(*) FROM removed) WHERE run_id=$1::uuid AND model_id=$2`,
			t.RunID, t.ModelID, message); err != nil {
			return err
		}
		return completeBenchmarkRunIfDrained(ctx, tx, t.RunID)
	})
}

// ResetBenchmarkModelMissing gives a model that reappears a fresh allowance.
func (s *Store) ResetBenchmarkModelMissing(ctx context.Context, t BenchmarkTask) error {
	_, err := s.Pool.Exec(ctx, `UPDATE benchmark_summaries SET missing_checks=0 WHERE run_id=$1::uuid AND model_id=$2
		AND missing_checks=$3 AND EXISTS (SELECT 1 FROM benchmark_tasks
			WHERE run_id=$1::uuid AND model_id=$2 AND receipt_id=$4::uuid AND status='running' AND attempts=$5)`,
		t.RunID, t.ModelID, t.MissingChecks, t.ReceiptID, t.Attempts+1)
	return err
}

func lockBenchmarkRun(ctx context.Context, tx pgx.Tx, runID string) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM benchmark_runs WHERE id=$1::uuid FOR UPDATE`, runID)
	return err
}

func completeBenchmarkRunIfDrained(ctx context.Context, tx pgx.Tx, runID string) error {
	_, err := tx.Exec(ctx, `UPDATE benchmark_runs SET status='completed', completed_at=now()
		WHERE id=$1::uuid AND NOT EXISTS (SELECT 1 FROM benchmark_tasks WHERE run_id=$1::uuid)`, runID)
	return err
}

// FinishBenchmark carries a task outcome.
type FinishBenchmark struct {
	Success    bool
	Score      float64
	Confidence int
	Attempts   int
	LatencyMS  float64
	Result     json.RawMessage // optional payload
}

// FinishBenchmarkTask records a terminal outcome exactly once and completes
// the run when its queue is empty.
func (s *Store) FinishBenchmarkTask(ctx context.Context, t BenchmarkTask, f FinishBenchmark) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockBenchmarkRun(ctx, tx, t.RunID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM benchmark_tasks WHERE run_id=$1::uuid AND model_id=$2 AND receipt_id=$3::uuid
			AND status='running' AND attempts=$4`, t.RunID, t.ModelID, t.ReceiptID, t.Attempts+1)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // a recovered lease must not count the same task twice
		}
		if f.Result != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO benchmark_results (run_id, model_id, receipt_id, success, payload)
				VALUES ($1::uuid,$2,$3::uuid,$4,$5::jsonb) ON CONFLICT (run_id, model_id, receipt_id) DO NOTHING`,
				t.RunID, t.ModelID, t.ReceiptID, f.Success, string(f.Result)); err != nil {
				return err
			}
		}
		succeeded, failed := 0, 1
		if f.Success {
			succeeded, failed = 1, 0
		}
		if _, err := tx.Exec(ctx, `UPDATE benchmark_summaries SET completed=completed+1, succeeded=succeeded+$1, failed=failed+$2,
			total_score=total_score+$3, total_confidence=total_confidence+$4, total_attempts=total_attempts+$5, total_latency_ms=total_latency_ms+$6
			WHERE run_id=$7::uuid AND model_id=$8`, succeeded, failed, f.Score, f.Confidence, f.Attempts, f.LatencyMS, t.RunID, t.ModelID); err != nil {
			return err
		}
		return completeBenchmarkRunIfDrained(ctx, tx, t.RunID)
	})
}

// BenchmarkResults pages the stored per-task results of a run.
func (s *Store) BenchmarkResults(ctx context.Context, id string, limit, offset int) ([]map[string]any, error) {
	rows, err := s.Pool.Query(ctx, `SELECT model_id, receipt_id::text, success, payload FROM benchmark_results
		WHERE run_id = $1::uuid ORDER BY model_id, receipt_id LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var model, receipt string
		var success bool
		var payload []byte
		if err := rows.Scan(&model, &receipt, &success, &payload); err != nil {
			return nil, err
		}
		item := map[string]any{}
		if len(payload) > 0 {
			if err := json.Unmarshal(payload, &item); err != nil {
				return nil, err
			}
		}
		item["model_id"], item["receipt_id"], item["success"] = model, receipt, success
		out = append(out, item)
	}
	return out, rows.Err()
}

// ReceiptForBenchmark loads a verified receipt (any owner) as the expected
// extraction together with the path of its first photo.
func (s *Store) ReceiptForBenchmark(ctx context.Context, receiptID string) (*domain.ReceiptWithDetails, error) {
	return s.ReceiptDetails(ctx, receiptID, Scope{CanSeeAll: true})
}

// BenchmarkRunSettings are the run-level settings a rerun inherits.
type BenchmarkRunSettings struct {
	TimeoutSeconds    int
	Policy            string
	AbsoluteThreshold *string
	RelativeThreshold *string
	ApplyFlags        bool
}

// BenchmarkSettings returns the timeout and council settings of a run.
func (s *Store) BenchmarkSettings(ctx context.Context, id string) (BenchmarkRunSettings, error) {
	var b BenchmarkRunSettings
	err := s.Pool.QueryRow(ctx, `SELECT request_timeout_seconds, council_policy, council_absolute_threshold::text,
		council_relative_threshold::text, apply_council_flags FROM benchmark_runs WHERE id = $1::uuid`, id).
		Scan(&b.TimeoutSeconds, &b.Policy, &b.AbsoluteThreshold, &b.RelativeThreshold, &b.ApplyFlags)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return b, err
}

// BenchmarkCell is the compact outcome of one (model, receipt) task, without
// the bulky expected/actual payloads.
type BenchmarkCell struct {
	ModelID   string
	ReceiptID string
	Success   bool
	Scores    map[string]any
	ElapsedMS *float64
	LoadMS    *float64 // model load time summed over the calls (Ollama telemetry)
	GenMS     *float64 // prompt evaluation plus generation time summed over the calls
	Calls     int
	Error     *string
	ErrorKind *string
	Snapshots []byte // expected and actual, when asked for or when the result predates numeric scoring
}

// BenchmarkCells returns every stored task outcome of a run. With snapshots,
// every successful cell carries its expected and actual values.
func (s *Store) BenchmarkCells(ctx context.Context, id string, snapshots bool) ([]BenchmarkCell, error) {
	rows, err := s.Pool.Query(ctx, `SELECT model_id, receipt_id::text, success, payload->'scores',
		(payload->'metadata'->>'elapsed_ms')::float8,
		(SELECT sum((c->>'load_ms')::float8) FROM jsonb_array_elements(CASE WHEN jsonb_typeof(payload->'metadata'->'calls') = 'array' THEN payload->'metadata'->'calls' ELSE '[]'::jsonb END) c),
		(SELECT sum(COALESCE((c->>'prompt_eval_ms')::float8, 0) + COALESCE((c->>'eval_ms')::float8, 0))
		   FROM jsonb_array_elements(CASE WHEN jsonb_typeof(payload->'metadata'->'calls') = 'array' THEN payload->'metadata'->'calls' ELSE '[]'::jsonb END) c
		  WHERE c ? 'eval_ms' OR c ? 'prompt_eval_ms'),
		CASE WHEN jsonb_typeof(payload->'metadata'->'calls') = 'array' THEN jsonb_array_length(payload->'metadata'->'calls') ELSE 0 END,
		payload->>'error', payload->>'error_kind',
		CASE WHEN success AND ($2::boolean OR payload->'scores'->'numbers' IS NULL)
		    AND payload ? 'expected' AND payload ? 'actual'
		    THEN jsonb_build_array(payload->'expected', payload->'actual') END
		FROM benchmark_results WHERE run_id = $1::uuid ORDER BY model_id, receipt_id`, id, snapshots)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BenchmarkCell{}
	for rows.Next() {
		var c BenchmarkCell
		var scores []byte
		if err := rows.Scan(&c.ModelID, &c.ReceiptID, &c.Success, &scores, &c.ElapsedMS, &c.LoadMS, &c.GenMS, &c.Calls, &c.Error, &c.ErrorKind, &c.Snapshots); err != nil {
			return nil, err
		}
		if len(scores) > 0 && string(scores) != "null" {
			if err := json.Unmarshal(scores, &c.Scores); err != nil {
				return nil, err
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// BenchmarkIssues lists the unfinished tasks of a run that recorded a reason.
func (s *Store) BenchmarkIssues(ctx context.Context, id string) ([]domain.BenchmarkIssue, error) {
	rows, err := s.Pool.Query(ctx, `SELECT model_id, receipt_id::text, status, attempts, retry_at, last_error
		FROM benchmark_tasks WHERE run_id = $1::uuid AND last_error IS NOT NULL ORDER BY model_id, receipt_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BenchmarkIssue{}
	for rows.Next() {
		var i domain.BenchmarkIssue
		var retryAt *time.Time
		if err := rows.Scan(&i.ModelID, &i.ReceiptID, &i.Status, &i.Attempts, &retryAt, &i.Reason); err != nil {
			return nil, err
		}
		i.RetryAt = ts(retryAt)
		out = append(out, i)
	}
	return out, rows.Err()
}
