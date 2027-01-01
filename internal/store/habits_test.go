package store

import (
	"slices"
	"testing"
	"time"
)

func TestHabitFilters(t *testing.T) {
	ctx := t.Context()
	pool := newDB(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s := Store{Pool: pool}
	today := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	insert := func(sql string, args ...any) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, sql+" RETURNING id::text", args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	owner := insert("INSERT INTO users(username, hashed_password) VALUES ('alice','h')")
	other := insert("INSERT INTO users(username, hashed_password) VALUES ('bob','h')")
	bill := func(user, name, date, category, currency, total string, verified bool) string {
		return insert(`INSERT INTO receipts(user_id,merchant_name,date,category,currency,total,verified,status)
			VALUES ($1,$2,$3,$4,$5,$6,$7,CASE WHEN $7 THEN 'verified' ELSE 'unverified' END)`,
			user, name, date, category, currency, total, verified)
	}
	bill(owner, "Old", "2026-02-28", "other", "USD", "1.00", true)
	a := bill(owner, "Mart", "2026-03-24", "grocery", "EUR", "2.00", true)
	b := bill(owner, "Mart", "2026-03-25", "grocery", "EUR", "3.01", true)
	c := bill(owner, "Bakery", "2026-03-31", "other", "USD", "4.00", true)
	bill(owner, "Tomorrow", "2026-04-01", "hidden", "EUR", "5.00", true)
	bill(owner, "Draft", "2026-03-31", "hidden", "EUR", "6.00", false)
	foreign := bill(other, "Private", "2026-03-31", "hidden", "EUR", "7.00", true)
	collection := insert("INSERT INTO collections(user_id,name,color) VALUES ($1,'Food','#000000')", owner)
	if _, err := pool.Exec(ctx, "INSERT INTO receipt_collections VALUES ($1,$2)", b, collection); err != nil {
		t.Fatal(err)
	}
	for id, names := range map[string][]string{a: {"Milk"}, b: {" milk ", "50%_Off", "50%_Off"}, c: {"50XXOff"}} {
		for _, name := range names {
			insert(`INSERT INTO line_items(receipt_id,description,original_description,quantity,unit_price,total_price)
				VALUES ($1,$2::text,$2::text,1,1,1)`, id, name)
		}
	}

	preview := func(f HabitFilter, count int) HabitPreview {
		t.Helper()
		p, err := s.HabitPreview(ctx, owner, today, f)
		if err != nil || p.Count != count || p.Receipts == nil || p.Totals == nil ||
			!slices.Equal(p.Merchants, []string{"Bakery", "Mart", "Old"}) ||
			!slices.Equal(p.Categories, []string{"grocery", "other"}) {
			t.Fatalf("filter %+v got %+v, %v", f, p, err)
		}
		return p
	}
	p := preview(HabitFilter{Months: 1}, 3)
	if len(p.Totals) != 2 || p.Totals[0].Currency != "EUR" || p.Totals[0].Amount != "5.01" || p.Totals[1].Amount != "4.00" {
		t.Fatal(p)
	}
	preview(HabitFilter{Weeks: 1}, 2)
	preview(HabitFilter{DateFrom: "2026-03-24", DateTo: "2026-03-25"}, 2)
	preview(HabitFilter{Receipts: 1, ReceiptIDs: []string{b, foreign}}, 0)
	preview(HabitFilter{Weeks: 1, Merchants: []string{"Mar"}}, 0)
	preview(HabitFilter{Months: 1, Category: "grocery"}, 2)
	preview(HabitFilter{Months: 1, MinTotal: "3.01", MaxTotal: "3.01"}, 1)
	preview(HabitFilter{Months: 1, Product: "%_o"}, 1)
	preview(HabitFilter{Months: 1, CollectionID: collection}, 1)
	f := HabitFilter{Receipts: 2, Merchants: []string{"Mart"}, ReceiptIDs: []string{a, foreign}}
	p = preview(f, 1)
	if len(p.Receipts) != 2 || p.Receipts[0].ID != b || p.Receipts[1].ID != a || p.Totals[0].Amount != "2.00" {
		t.Fatal(p)
	}
	rows, err := s.HabitRows(ctx, owner, today, f)
	if err != nil || len(rows) == 0 || rows[0].Count != 1 || rows[0].Amount != "2.00" {
		t.Fatal(rows, err)
	}
	rows, err = s.HabitRows(ctx, owner, today, HabitFilter{Months: 1, Mode: "recurring"})
	if err != nil || len(rows) < 3 || rows[2].Kind != "item" || rows[2].Label != "milk" || rows[2].Days != 2 {
		t.Fatal(rows, err)
	}
}

func TestHabitPreviewBoundsOnlyReceiptList(t *testing.T) {
	ctx := t.Context()
	pool := newDB(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s := Store{Pool: pool}
	var owner string
	if err := pool.QueryRow(ctx, "INSERT INTO users(username, hashed_password) VALUES ('alice','h') RETURNING id::text").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	f := HabitFilter{Weeks: 1}
	p, err := s.HabitPreview(ctx, owner, today, f)
	if err != nil || p.Count != 0 || p.Merchants == nil || p.Categories == nil || p.Receipts == nil || p.Totals == nil {
		t.Fatal(p, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO receipts(user_id,merchant_name,date,total,verified,status)
		SELECT $1, 'Mart', '2026-03-31', 0.01, true, 'verified' FROM generate_series(1,201)`, owner); err != nil {
		t.Fatal(err)
	}
	p, err = s.HabitPreview(ctx, owner, today, f)
	if err != nil || p.Count != 201 || len(p.Receipts) != 200 || len(p.Totals) != 1 || p.Totals[0].Amount != "2.01" {
		t.Fatalf("count %d candidates %d totals %v: %v", p.Count, len(p.Receipts), p.Totals, err)
	}
}
