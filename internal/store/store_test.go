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

func TestLegacyVATIdentities(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE " + ledgerTable + " (version text PRIMARY KEY)")
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.version == "009_vat_identity" {
			break
		}
		exec(m.sql)
		exec("INSERT INTO "+ledgerTable+" VALUES ($1)", m.version)
	}
	exec(`INSERT INTO users(username,hashed_password) VALUES ('synthetic','unused');
 INSERT INTO user_vat_profile_rates SELECT id,'DE',.085 FROM users;
 INSERT INTO user_archived_vat_rates SELECT id,'DE',.085 FROM users;
 INSERT INTO receipts(user_id,merchant_name,date,total,verified,status)
 SELECT id,'Example','2025-01-02',123.45,true,'verified' FROM users;
 INSERT INTO taxes(receipt_id,name,rate,amount)
 SELECT id,label,rate,1.23 FROM receipts CROSS JOIN (VALUES
 ('VAT',19),('MwSt 7,00%',NULL),('USt.',.085),('Mehrwertsteuer',7),
 ('VAT 17%',NULL),('VAT 19.7%',NULL),('VAT 7%',.19),('Tax A',.19),('VAT',1),('Sales tax',.19)
 ) AS fixture(label,rate)`)
	for range 2 {
		if err := Migrate(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	var mapped, pending, other, unchanged int
	err = pool.QueryRow(ctx, `SELECT
 count(*) FILTER(WHERE tax_kind='registered' AND vat_owner=user_id AND
 (rate=.19 AND extracted_rate='19.0000' OR rate=.07 AND original_name IN ('MwSt 7,00%','Mehrwertsteuer') OR rate=.085)),
 count(*) FILTER(WHERE tax_kind='pending' AND vat_review IS NOT NULL),
 count(*) FILTER(WHERE tax_kind='other' AND name='Sales tax'),
 count(*) FILTER(WHERE verified AND total=123.45 AND date='2025-01-02' AND amount=1.23)
 FROM taxes JOIN receipts ON receipts.id=receipt_id`).Scan(&mapped, &pending, &other, &unchanged)
	if err != nil || mapped != 4 || pending != 5 || other != 1 || unchanged != 10 {
		t.Fatalf("mapped %d pending %d other %d unchanged %d: %v", mapped, pending, other, unchanged, err)
	}
}
