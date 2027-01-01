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
		{"Mart", "2026-03-01", "Tea", "EUR", 1, 2},
		{"Shop", "2026-03-10", "Tea", "EUR", 1, 4},
		{"Mart", "2026-03-15", "Tea", "EUR", 1, 3},
		{"Mart", "2026-03-30", "Tea", "EUR", 1, 3},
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
	tea := read("Tea")
	if len(tea) != 5 || tea[2].Label != "Tea" || tea[3].Label != "Tea | Mart" {
		t.Fatal(tea)
	}
	h := tea[2].History
	if h == nil || h.Up != 1 || h.Down != 1 || h.Flat != 1 || h.Percent != "50.00" || len(h.Points) != 4 || h.Points[1] != (PricePoint{"2026-03-10", "4.0000", "Shop"}) {
		t.Fatal(h)
	}
	rows := read("MiLK")
	if h := rows[2].History; h == nil || len(h.Points) != 2 || h.Points[0].Price != "1.7500" {
		t.Fatal(h)
	}
	rows[2].History = nil
	want := []HabitRow{
		{"EUR", "first_day_unit_price", "01 Mar '26", 2, "1.7500", 1, nil},
		{"EUR", "last_day_unit_price", "31 Mar '26", 1, "3.0000", 1, nil},
		{"EUR", "unit_price_change", "milk 1l", 3, "1.2500", 2, nil},
		{"EUR", "store_unit_price", "Mart", 2, "1.7500", 1, nil},
		{"EUR", "store_unit_price", "Bakery", 1, "3.0000", 1, nil},
	}
	if len(rows) != len(want) {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if !strings.Contains(strings.ToLower(row.Label), "milk 1l") || !strings.Contains(strings.ToLower(row.Label), strings.ToLower(want[i].Label)) {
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

	// A spike in the omitted middle still counts, even with no net change.
	_, err := pool.Exec(ctx, `WITH r AS (
 INSERT INTO receipts(user_id,merchant_name,date,total,currency,verified,status)
 SELECT $1,'Mart',date '2026-03-01'+i,CASE WHEN i=6 THEN 4 ELSE 2 END,'EUR',true,'verified'
 FROM generate_series(0,12) AS i RETURNING id,total)
 INSERT INTO line_items(receipt_id,description,original_description,quantity,unit_price,total_price)
 SELECT id,'Juice','Juice',1,total,total FROM r`, owner)
	if err != nil {
		t.Fatal(err)
	}
	juice := read("juice")
	if len(juice) != 3 {
		t.Fatal(juice)
	}
	h = juice[2].History
	if h == nil || h.Up != 1 || h.Down != 1 || h.Flat != 10 || h.Percent != "0.00" || len(h.Points) != 12 || h.Points[6].Date != "2026-03-08" {
		t.Fatal(h)
	}
}
