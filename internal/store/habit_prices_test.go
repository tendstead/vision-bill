package store

import (
	"strings"
	"testing"
	"time"
)

func TestHabitPriceRows(t *testing.T) {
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
	for _, item := range []struct {
		shop, date, name, unit string
		qty, price             int
	}{
		{"Mart", "2026-03-01", "Milk 1l", "EUR", 3, 2},
		{"Mart", "2026-03-01", "milk 1l", "EUR", 1, 1},
		{"Bakery", "2026-03-31", " MILK  1L ", "EUR", 1, 3},
		{"Bakery", "2026-03-31", "Milk 2l", "EUR", 1, 7},
		{"Bakery", "2026-03-31", "Milk 1l", "USD", 1, 6},
		{"Bakery", "2026-03-31", "Milk 1l", "EUR", -1, 7},
		{"Mart", "2026-03-31", "Bread", "EUR", 1, 2},
		{"Bakery", "2026-03-31", "Bread", "EUR", 1, 3},
	} {
		_, err := pool.Exec(ctx, `WITH r AS (INSERT INTO receipts(user_id,merchant_name,date,total,currency,verified,status)
 VALUES ($1,$2,$3,$6::numeric*$7::numeric,$4,true,'verified') RETURNING id)
 INSERT INTO line_items(receipt_id,description,original_description,quantity,unit_price,total_price)
 SELECT id,$5::text,$5::text,$6,$7,$6*$7 FROM r`, owner, item.shop, item.date, item.unit, item.name, item.qty, item.price)
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(product string) []HabitRow {
		rows, err := s.HabitRows(ctx, owner, time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC), HabitFilter{Mode: "prices", Months: 1, Product: product})
		if err != nil {
			t.Fatal(err)
		}
		for len(rows) > 0 && rows[0].Kind == "total" {
			rows = rows[1:]
		}
		return rows
	}
	rows := read("MiLK")
	want := []HabitRow{
		{"EUR", "first_day_unit_price", "01 Mar '26", 2, "1.7500", 1},
		{"EUR", "last_day_unit_price", "31 Mar '26", 1, "3.0000", 1},
		{"EUR", "unit_price_change", "milk 1l", 3, "1.2500", 2},
		{"EUR", "store_unit_price", "Mart", 2, "1.7500", 1},
		{"EUR", "store_unit_price", "Bakery", 1, "3.0000", 1},
	}
	if len(rows) != len(want) {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if !strings.Contains(row.Label, "milk 1l") || !strings.Contains(row.Label, want[i].Label) {
			t.Fatal(row)
		}
		row.Label = want[i].Label
		if row != want[i] {
			t.Fatal(row, want[i])
		}
	}
	if got := read("bread"); len(got) != 2 || got[0].Kind != "store_unit_price" {
		t.Fatal(got)
	}
	if got := read("2l"); len(got) != 0 {
		t.Fatal(got)
	}
}
