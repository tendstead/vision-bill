package store

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tendstead/vision-bill/internal/testdb"
)

func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, _ := testdb.New(t)
	return pool
}

func TestFreshInstall(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err != nil { // idempotent
		t.Fatal(err)
	}
	var v string
	if err := pool.QueryRow(ctx, "SELECT version_num FROM alembic_version").Scan(&v); err != nil || v != LegacyHead {
		t.Fatalf("legacy marker %q %v", v, err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM tags").Scan(&n); err != nil || n != 16 {
		t.Fatalf("seed tags %d %v", n, err)
	}
	if ok, err := SchemaReady(ctx, pool); err != nil || !ok {
		t.Fatalf("not ready: %v %v", ok, err)
	}
}

func TestAdoptExistingDatabase(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	ms, _ := loadMigrations()
	// Simulate an existing database: schema + legacy marker, no ledger.
	if _, err := pool.Exec(ctx, ms[0].sql); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "CREATE TABLE alembic_version (version_num varchar(32) PRIMARY KEY); INSERT INTO alembic_version VALUES ('0010')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO users (username, hashed_password) VALUES ('keep', 'h')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		WITH existing_receipt AS (
			INSERT INTO receipts (merchant_name, date) VALUES ('Shop', '2025-03-04') RETURNING id
		)
		INSERT INTO line_items (receipt_id, description, original_description, quantity, unit_price, total_price)
		SELECT id, 'Item', 'Item', 1, 999999999999.99, 999999999999.99 FROM existing_receipt
	`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil || n != 1 {
		t.Fatalf("data lost: %d %v", n, err)
	}
	var price string
	if err := pool.QueryRow(ctx, "SELECT unit_price::text FROM line_items").Scan(&price); err != nil || price != "999999999999.9900" {
		t.Fatalf("existing unit price after migration: %q, %v", price, err)
	}
}

func TestRejectsOtherRevisionsAndDrift(t *testing.T) {
	ctx := context.Background()
	for _, rev := range []string{"0009", "0020"} {
		pool := newDB(t)
		if _, err := pool.Exec(ctx, "CREATE TABLE alembic_version (version_num varchar(32)); INSERT INTO alembic_version VALUES ('"+rev+"')"); err != nil {
			t.Fatal(err)
		}
		if err := Migrate(ctx, pool); err == nil || !strings.Contains(err.Error(), rev) {
			t.Fatalf("rev %s: %v", rev, err)
		}
	}
	pool := newDB(t)
	if _, err := pool.Exec(ctx, "CREATE TABLE alembic_version (version_num varchar(32)); INSERT INTO alembic_version VALUES ('0010')"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err == nil || !strings.Contains(err.Error(), "missing columns") {
		t.Fatalf("drift not detected: %v", err)
	}
	pool = newDB(t)
	if _, err := pool.Exec(ctx, "CREATE TABLE receipts (id int)"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err == nil {
		t.Fatal("unmarked database adopted")
	}
}
