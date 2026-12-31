package store

import (
	"context"
	"time"
)

// AnalysisStats summarizes completed analysis attempts in the last 30 days.
// A retry adds an attempt but does not create another submission.
type AnalysisStats struct {
	Submissions int64    `json:"submissions"`
	Attempts    int64    `json:"attempts"`
	Analyzed    int64    `json:"analyzed"`
	Timeouts    int64    `json:"timed_out"`
	Failed      int64    `json:"failed"`
	Unreadable  int64    `json:"unreadable"`
	Cancelled   int64    `json:"cancelled"`
	MedianMS    *float64 `json:"median_ms"`
	P95MS       *float64 `json:"p95_ms"`
}

// RecordAnalysis runs outside the receipt transaction. Never store provider
// responses, error messages or receipt contents in the performance summary.
func (s *Store) RecordAnalysis(ctx context.Context, id, outcome string, elapsed time.Duration) error {
	_, err := s.Pool.Exec(ctx, `WITH expired AS (
 DELETE FROM analysis_samples WHERE id IN (
 SELECT id FROM analysis_samples WHERE completed_at < now()-interval '30 days'
 ORDER BY completed_at LIMIT 100))
 INSERT INTO analysis_samples(image_id,outcome,duration_ms) VALUES ($1,$2,$3)`, id, outcome, elapsed.Milliseconds())
	return err
}

func (s *Store) AnalysisStats(ctx context.Context) (AnalysisStats, error) {
	var a AnalysisStats
	err := s.Pool.QueryRow(ctx, `SELECT count(DISTINCT image_id),count(*),
 count(*) FILTER(WHERE outcome='analyzed'),count(*) FILTER(WHERE outcome='timed_out'),
 count(*) FILTER(WHERE outcome='failed'),count(*) FILTER(WHERE outcome='unreadable'),
 count(*) FILTER(WHERE outcome='cancelled'),
 percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms),
 percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms)
 FROM analysis_samples WHERE completed_at >= now()-interval '30 days'`).Scan(&a.Submissions, &a.Attempts, &a.Analyzed, &a.Timeouts, &a.Failed, &a.Unreadable, &a.Cancelled, &a.MedianMS, &a.P95MS)
	return a, err
}
