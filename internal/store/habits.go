package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// HabitFilter contains one validated scope plus optional receipt constraints.
type HabitFilter struct {
	Weeks        int      `json:"weeks"`
	Months       int      `json:"months"`
	Receipts     int      `json:"receipts"`
	DateFrom     string   `json:"date_from"`
	DateTo       string   `json:"date_to"`
	CollectionID string   `json:"collection_id"`
	Category     string   `json:"category"`
	MinTotal     string   `json:"min_total"`
	MaxTotal     string   `json:"max_total"`
	Product      string   `json:"product"`
	Mode         string   `json:"mode"`
	Question     string   `json:"question"`
	Locale       string   `json:"locale"`
	Merchants    []string `json:"merchants"`
	ReceiptIDs   []string `json:"receipt_ids"`
}

type HabitPreview struct {
	Count      int            `json:"count"`
	Totals     []HabitTotal   `json:"totals"`
	Merchants  []string       `json:"merchants"`
	Categories []string       `json:"categories"`
	Receipts   []HabitReceipt `json:"receipts"`
}

type HabitTotal struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}

type HabitReceipt struct {
	ID       string `json:"id"`
	Merchant string `json:"merchant"`
	Date     string `json:"date"`
	Currency string `json:"currency"`
	Total    string `json:"total"`
}

func (f HabitFilter) args(owner string, today time.Time) pgx.NamedArgs {
	return pgx.NamedArgs{
		"owner": owner, "today": today.UTC().Format(time.DateOnly),
		"weeks": f.Weeks, "months": f.Months, "receipts": f.Receipts,
		"dateFrom": f.DateFrom, "dateTo": f.DateTo, "collection": f.CollectionID,
		"category": f.Category, "minTotal": f.MinTotal, "maxTotal": f.MaxTotal,
		"product": f.Product, "merchants": f.Merchants, "ids": f.ReceiptIDs,
		"recurring": f.Mode == "recurring",
	}
}

const habitOrder = `date DESC, "time" DESC NULLS LAST, created_at DESC NULLS LAST, id DESC`

// Options come from eligible history. Apply last-N to matches, then allow
// manual selection only within that set, even for an administrator.
const habitSelection = `
 WITH eligible AS (
 SELECT id, currency, category, merchant_name, total, date, "time", created_at
 FROM receipts WHERE user_id=@owner::uuid AND verified AND status='verified' AND date <= @today::date
 ), matches AS (
 SELECT * FROM eligible r
 WHERE (@weeks::int=0 OR date > @today::date - @weeks::int * 7)
 AND (@months::int=0 OR date > @today::date - make_interval(months => @months::int))
 AND (@dateFrom::text='' OR date >= nullif(@dateFrom,'')::date)
 AND (@dateTo::text='' OR date <= nullif(@dateTo,'')::date)
 AND (coalesce(cardinality(@merchants::text[]),0)=0 OR merchant_name=ANY(@merchants))
 AND (@category::text='' OR category=@category)
 AND (@minTotal::text='' OR total >= nullif(@minTotal,'')::numeric)
 AND (@maxTotal::text='' OR total <= nullif(@maxTotal,'')::numeric)
 AND (@collection::text='' OR EXISTS (
   SELECT 1 FROM receipt_collections rc JOIN collections c ON c.id=rc.collection_id
   WHERE rc.receipt_id=r.id AND c.user_id=@owner AND c.id=nullif(@collection,'')::uuid))
 AND (@product::text='' OR EXISTS (
   SELECT 1 FROM line_items li WHERE li.receipt_id=r.id AND strpos(lower(li.description),lower(@product))>0))
 ORDER BY ` + habitOrder + `
 LIMIT nullif(@receipts::int,0)
 ), recent AS (
 SELECT * FROM matches WHERE coalesce(cardinality(@ids::text[]),0)=0 OR id=ANY(@ids::text[]::uuid[])
 )`

// HabitPreview returns the selection totals and a bounded list of candidates
// from the same database snapshot, before applying manual IDs to the list.
func (s *Store) HabitPreview(ctx context.Context, owner string, today time.Time, f HabitFilter) (HabitPreview, error) {
	var p HabitPreview
	err := s.Pool.QueryRow(ctx, habitSelection+`
 SELECT (SELECT count(*) FROM recent),
   (SELECT coalesce(jsonb_agg(t ORDER BY currency),'[]') FROM (
     SELECT currency, sum(total)::text AS amount FROM recent GROUP BY currency
   ) t),
   ARRAY(SELECT DISTINCT merchant_name FROM eligible ORDER BY merchant_name),
   ARRAY(SELECT DISTINCT category FROM eligible ORDER BY category),
   (SELECT coalesce(jsonb_agg(jsonb_build_object(
     'id', id, 'merchant', merchant_name, 'date', date, 'currency', currency, 'total', total::text
   ) ORDER BY `+habitOrder+`),'[]') FROM (SELECT * FROM matches ORDER BY `+habitOrder+` LIMIT 200) m)`,
		f.args(owner, today)).Scan(&p.Count, &p.Totals, &p.Merchants, &p.Categories, &p.Receipts)
	return p, err
}

// HabitRow counts distinct receipts and shopping days even for repeated lines.
type HabitRow struct {
	Currency string `json:"currency"`
	Kind     string `json:"group"`
	Label    string `json:"label,omitempty"`
	Count    int    `json:"receipts"`
	Amount   string `json:"amount"`
	Days     int    `json:"distinct_days,omitempty"`
}

// HabitRows retains a ninth row to signal omitted lower-ranked groups.
func (s *Store) HabitRows(ctx context.Context, owner string, today time.Time, f HabitFilter) ([]HabitRow, error) {
	if metrics, ok := comparisonQueries[f.Mode]; ok {
		query := habitSelection + ", combined AS (" + comparisonTotals + metrics + ") metrics) SELECT currency,kind,label,n,amount,days FROM combined ORDER BY priority,currency"
		rows, err := s.Pool.Query(ctx, query, f.args(owner, today))
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[HabitRow])
	}
	rows, err := s.Pool.Query(ctx, habitSelection+`, groups AS (
 SELECT currency,'total' AS kind,'' AS label,count(*) AS n,sum(total) AS amount,count(DISTINCT date) AS days
 FROM recent GROUP BY currency
 UNION ALL
 SELECT currency,'category',category,count(*),sum(total),count(DISTINCT date) FROM recent GROUP BY currency,category
 UNION ALL
 SELECT currency,'merchant',merchant_name,count(*),sum(total),count(DISTINCT date) FROM recent GROUP BY currency,merchant_name
 UNION ALL
 SELECT currency,'item',lower(trim(li.description)),count(DISTINCT r.id),sum(li.total_price),count(DISTINCT date)
 FROM recent r JOIN line_items li ON li.receipt_id=r.id
 WHERE trim(li.description) <> '' GROUP BY currency,lower(trim(li.description))
 ), ranked AS (
 SELECT *,row_number() OVER (PARTITION BY currency,kind ORDER BY
 CASE WHEN @recurring::boolean THEN days END DESC,
 CASE WHEN kind='item' THEN n END DESC,amount DESC,label) AS rank
 FROM groups
 )
 SELECT currency,kind,left(label,48),n,amount::text,CASE WHEN @recurring THEN days ELSE 0 END
 FROM ranked WHERE rank<=9
 ORDER BY (kind='total') DESC,(@recurring AND kind='item' AND days>1) DESC,rank,kind,currency`, f.args(owner, today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[HabitRow])
}
