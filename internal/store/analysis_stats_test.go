package store

import (
	"testing"
	"time"
)

func TestPassiveAnalysisStats(t *testing.T) {
	ctx := t.Context()
	pool := newDB(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s := &Store{Pool: pool}
	var id string
	if err := pool.QueryRow(ctx, "INSERT INTO images DEFAULT VALUES RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	read := func() AnalysisStats {
		t.Helper()
		v, err := s.AnalysisStats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if read().MedianMS != nil {
		t.Fatal("missing samples reported as zero")
	}
	for _, attempt := range []struct {
		status  string
		elapsed time.Duration
	}{{"timed_out", 3 * time.Second}, {"analyzed", time.Second}} {
		if err := s.RecordAnalysis(ctx, id, attempt.status, attempt.elapsed); err != nil {
			t.Fatal(err)
		}
	}
	v := read()
	if v.Attempts != 2 || v.Submissions != 1 || v.Analyzed != 1 || v.Timeouts != 1 || v.MedianMS == nil || *v.MedianMS != 2000 || v.P95MS == nil || *v.P95MS != 2900 {
		t.Fatalf("unexpected measurements %+v", v)
	}
	if err := s.RecordAnalysis(ctx, id, "private error", time.Second); err == nil {
		t.Fatal("accepted arbitrary outcome")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM images WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if read().Attempts != 0 {
		t.Fatal("measurement survived deletion")
	}
}
