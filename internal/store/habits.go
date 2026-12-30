package store

import (
	"context"
	"time"
)

// HabitRow counts distinct receipts, including for repeated lines on one bill.
type HabitRow struct {
	Currency string `json:"currency"`
	Kind     string `json:"group"`
	Label    string `json:"label,omitempty"`
	Count    int    `json:"receipts"`
	Amount   string `json:"amount"`
}

// HabitRows always restricts the selection to the account, even for admins.
// A ninth row signals that some lower-ranked groups were omitted.
func (s *Store) HabitRows(ctx context.Context, owner string, today time.Time, weeks, receipts int) ([]HabitRow, error) {
	rows, err := s.Pool.Query(ctx, `
 WITH recent AS (
 SELECT id, currency, category, merchant_name, total FROM receipts
 WHERE user_id=$1 AND verified AND status='verified' AND date <= $2::date
 AND ($3::int=0 OR date > $2::date - ($3::int * 7))
 ORDER BY date DESC, "time" DESC NULLS LAST, created_at DESC NULLS LAST, id DESC
 LIMIT NULLIF($4::int,0)
 ), groups AS (
 SELECT currency,'total' AS kind,'' AS label,count(*) AS n,sum(total) AS amount FROM recent GROUP BY currency
 UNION ALL
 SELECT currency,'category',category,count(*),sum(total) FROM recent GROUP BY currency,category
 UNION ALL
 SELECT currency,'merchant',merchant_name,count(*),sum(total) FROM recent GROUP BY currency,merchant_name
 UNION ALL
 SELECT currency,'item',lower(trim(li.description)),count(DISTINCT r.id),sum(li.total_price)
 FROM recent r JOIN line_items li ON li.receipt_id=r.id
 WHERE trim(li.description) <> '' GROUP BY currency,lower(trim(li.description))
 ), ranked AS (
 SELECT *,row_number() OVER (PARTITION BY currency,kind ORDER BY
 CASE WHEN kind='item' THEN n END DESC,amount DESC,label) AS rank
 FROM groups
 )
 SELECT currency,kind,left(label,48),n,amount::text FROM ranked WHERE rank<=9
 ORDER BY (kind='total') DESC,rank,kind,currency`, owner, today.UTC().Format("2006-01-02"), weeks, receipts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HabitRow
	for rows.Next() {
		var row HabitRow
		if err := rows.Scan(&row.Currency, &row.Kind, &row.Label, &row.Count, &row.Amount); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
