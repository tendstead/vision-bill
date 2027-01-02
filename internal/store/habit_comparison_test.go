package store

import (
	"slices"
	"testing"
	"time"
)

func TestHabitComparisons(t *testing.T) {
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
	_, err := pool.Exec(ctx, `INSERT INTO receipts(user_id,merchant_name,date,total,currency,verified,status)
 SELECT $1, shop, '2026-03-01'::date + offset_days, amount, unit, true, 'verified'
 FROM (VALUES ('A',0,1,'EUR'), ('A',0,2,'EUR'), ('A',1,3,'EUR'), ('B',2,4,'EUR'),
 ('B',8,10,'EUR'), ('A',8,100,'USD'), ('A',12,400,'EUR')) bills(shop,offset_days,amount,unit)`, owner)
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	check := func(f HabitFilter, want ...HabitRow) {
		t.Helper()
		got, err := s.HabitRows(ctx, owner, today, f)
		if err != nil || len(got) == 0 || got[0].Kind != "total" {
			t.Fatal(got, err)
		}
		for len(got) > 0 && got[0].Kind == "total" {
			got = got[1:]
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%+v got %+v want %+v", f, got, want)
		}
	}
	check(HabitFilter{Mode: "frequency", Weeks: 2},
		HabitRow{"EUR", "mean_receipt", "", 5, "4.00", 4, nil}, HabitRow{"EUR", "mean_gap_days", "", 5, "2.67", 4, nil},
		HabitRow{"USD", "mean_receipt", "", 1, "100.00", 1, nil})
	check(HabitFilter{Mode: "stores", Weeks: 2, Merchants: []string{"B"}},
		HabitRow{"EUR", "store_total", "B", 2, "14.00", 2, nil}, HabitRow{"EUR", "store_mean_receipt", "B", 2, "7.00", 2, nil})
	check(HabitFilter{Mode: "unusual", Weeks: 2},
		HabitRow{"EUR", "median_positive_receipt", "", 5, "3.00", 4, nil}, HabitRow{"EUR", "high_receipt", "B", 1, "10.00", 1, nil})
	check(HabitFilter{Mode: "unusual", Weeks: 2, MinTotal: "2.00"})
	check(HabitFilter{Mode: "period", DateFrom: "2026-03-01", DateTo: "2026-03-10"},
		HabitRow{"EUR", "period_first_total", "2026-03-01 to 2026-03-05", 4, "10.00", 3, nil},
		HabitRow{"EUR", "period_second_total", "2026-03-06 to 2026-03-10", 1, "10.00", 1, nil},
		HabitRow{"EUR", "period_second_minus_first", "", 5, "0.00", 4, nil},
		HabitRow{"USD", "period_first_total", "2026-03-01 to 2026-03-05", 0, "0.00", 0, nil},
		HabitRow{"USD", "period_second_total", "2026-03-06 to 2026-03-10", 1, "100.00", 1, nil})
	check(HabitFilter{Mode: "period", Receipts: 1})
	check(HabitFilter{Mode: "period", Receipts: 2, Merchants: []string{"B"}},
		HabitRow{"EUR", "period_first_total", "2026-03-03 to 2026-03-05", 1, "4.00", 1, nil},
		HabitRow{"EUR", "period_second_total", "2026-03-06 to 2026-03-09", 1, "10.00", 1, nil},
		HabitRow{"EUR", "period_second_minus_first", "", 2, "6.00", 2, nil})
}
