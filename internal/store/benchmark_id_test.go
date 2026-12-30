package store

import (
	"context"
	"slices"
	"testing"
)

func TestBenchmarkIDBackfill(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	backfill := slices.IndexFunc(ms, func(m migration) bool { return m.version == "011_benchmark_id" })
	if backfill < 0 {
		t.Fatal("migration 011_benchmark_id not found")
	}
	// Apply every migration before 011, recording them in the ledger, so
	// Migrate has to backfill benchmark_id.
	for _, m := range ms[:backfill] {
		if _, err := pool.Exec(ctx, m.sql); err != nil {
			t.Fatalf("apply %s: %v", m.version, err)
		}
		if m.version == baseline {
			if _, err := pool.Exec(ctx, "CREATE TABLE alembic_version (version_num varchar(32) PRIMARY KEY); INSERT INTO alembic_version VALUES ('0010')"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := pool.Exec(ctx, "CREATE TABLE "+ledgerTable+" (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
		t.Fatal(err)
	}
	for _, m := range ms[:backfill] {
		if _, err := pool.Exec(ctx, "INSERT INTO "+ledgerTable+" (version) VALUES ($1)", m.version); err != nil {
			t.Fatal(err)
		}
	}

	insert := func(id, parent, comparison string) {
		t.Helper()
		var parentArg, comparisonArg any
		if parent != "" {
			parentArg = parent
		}
		if comparison != "" {
			comparisonArg = comparison
		}
		if _, err := pool.Exec(ctx, `INSERT INTO benchmark_runs (id, model_ids, receipt_ids, dataset_fingerprint, prompt_version, scoring_version, parent_run_id, comparison_id)
			VALUES ($1::uuid, '[]'::jsonb, '[]'::jsonb, 'fp', '1', '1', $2::uuid, $3::uuid)`, id, parentArg, comparisonArg); err != nil {
			t.Fatal(err)
		}
	}
	const (
		root      = "11111111-1111-1111-1111-111111111111"
		child     = "22222222-2222-2222-2222-222222222222"
		grand     = "33333333-3333-3333-3333-333333333333"
		comp      = "44444444-4444-4444-4444-444444444444"
		arm1      = "55555555-5555-5555-5555-555555555555"
		arm2      = "66666666-6666-6666-6666-666666666666"
		indep     = "77777777-7777-7777-7777-777777777777"
		compRoot  = "88888888-8888-8888-8888-888888888888"
		compChild = "99999999-9999-9999-9999-999999999999"
		compID    = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		cycleA    = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		cycleB    = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	)
	insert(root, "", "")
	insert(child, root, "")
	insert(grand, child, "")
	insert(arm1, "", comp)
	insert(arm2, "", comp)
	insert(indep, "", "")
	insert(compRoot, "", compID)
	insert(compChild, compRoot, "")
	insert(cycleA, "", "")
	insert(cycleB, cycleA, "")
	if _, err := pool.Exec(ctx, "UPDATE benchmark_runs SET parent_run_id=$1::uuid WHERE id=$2::uuid", cycleB, cycleA); err != nil {
		t.Fatal(err)
	}

	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	rows, err := pool.Query(ctx, "SELECT id::text, benchmark_id::text FROM benchmark_runs")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, bid string
		if err := rows.Scan(&id, &bid); err != nil {
			t.Fatal(err)
		}
		got[id] = bid
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		root: root, child: root, grand: root,
		arm1: comp, arm2: comp,
		indep:    indep,
		compRoot: compID, compChild: compID,
	}
	for id, bid := range want {
		if got[id] != bid {
			t.Errorf("run %s: benchmark_id %q, want %q", id, got[id], bid)
		}
	}
	for _, id := range []string{cycleA, cycleB} {
		if got[id] == "" {
			t.Errorf("cyclic run %s has no benchmark_id", id)
		}
	}
	// An older release still creates runs after a rollback.
	if _, err := pool.Exec(ctx, `INSERT INTO benchmark_runs (model_ids, receipt_ids, dataset_fingerprint, prompt_version, scoring_version)
		VALUES ('[]'::jsonb, '[]'::jsonb, 'fp', '1', '1')`); err != nil {
		t.Fatal(err)
	}
}
