package store

import (
	"strings"
	"testing"
	"time"
)

func TestHabitProductSelection(t *testing.T) {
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
	_, err := pool.Exec(ctx, `WITH r AS (INSERT INTO receipts(user_id,merchant_name,date,total,currency,verified,status)
 SELECT $1,shop,'2026-03-01'::date+day_no,20,'EUR',true,'verified' FROM (VALUES ('Mart',1),('Shop',2),('Elsewhere',3)) v(shop,day_no) RETURNING id,merchant_name)
 INSERT INTO line_items(receipt_id,description,original_description,quantity,unit_price,total_price)
 SELECT id,name,name,1,cost,cost FROM r JOIN (VALUES
 ('Mart','Coffee',3),('Mart','Coffee filter',2),('Shop','Dark roast',4),('Elsewhere','Coffee',9)) v(shop,name,cost) ON shop=merchant_name`, owner)
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	f := HabitFilter{Mode: "prices", Weeks: 2, ProductSearch: "COFFEE"}
	p, err := s.HabitPreview(ctx, owner, today, f)
	if err != nil || len(p.Products) != 3 || p.Count != 3 {
		t.Fatal(p, err)
	}
	f.Products = []HabitProduct{{Merchant: "Mart", Description: " COFFEE "}}
	f.ProductSearch = "roast"
	p, err = s.HabitPreview(ctx, owner, today, f)
	if err != nil || len(p.Products) != 1 || p.Products[0].Merchant != "Shop" || p.Count != 1 || p.Totals[0].Amount != "3.00" {
		t.Fatal(p, err)
	}
	f.Products = append(f.Products, HabitProduct{Merchant: "Shop", Description: "Dark  roast"})
	f.ProductSearch = ""
	rows, err := s.HabitRows(ctx, owner, today, f)
	if err != nil || len(rows) != 1 || rows[0].Amount != "7.00" {
		t.Fatal(rows, err)
	}
	f.GroupProducts = true
	rows, err = s.HabitRows(ctx, owner, today, f)
	if err != nil || len(rows) != 6 || rows[3].Amount != "1.0000" || rows[4].Kind != "store_unit_price" {
		t.Fatal(rows, err)
	}
	f.Mode = "recurring"
	rows, err = s.HabitRows(ctx, owner, today, f)
	if err != nil || len(rows) < 2 || rows[1].Kind != "item" || rows[1].Count != 2 || rows[1].Amount != "7.00" {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		if strings.Contains(row.Label, "filter") {
			t.Fatal(row)
		}
	}

	f.Mode = "prices"
	f.Products = append(f.Products, HabitProduct{Merchant: "Elsewhere", Description: "Coffee"})
	rows, err = s.HabitRows(ctx, owner, today, f)
	if err != nil || len(rows) != 7 || rows[6].Kind != "store_unit_price" {
		t.Fatal(rows, err)
	}
}
