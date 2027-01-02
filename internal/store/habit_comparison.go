package store

// Each query is a fixed SQL fragment operating on the same recent rows as
// the totals. One snapshot keeps concurrent receipt edits out of comparisons.
var comparisonQueries = map[string]string{
	"period":    periodComparison,
	"stores":    storeComparison,
	"frequency": frequencyComparison,
	"unusual":   unusualComparison,
	"prices":    priceComparison,
}

const comparisonTotals = `
 SELECT currency,'total' AS kind,'' AS label,count(*) AS n,sum(total)::text AS amount,count(DISTINCT date) AS days,NULL::jsonb AS history,0 AS priority
 FROM recent GROUP BY currency
 UNION ALL
 SELECT metrics.*, row_number() OVER () FROM (`

// Calendar scopes include days without receipts. For a manual subset or
// last-N selection use the observed span. The second half gets any odd day.
const periodComparison = `WITH bounds AS (
 SELECT CASE
   WHEN @receipts>0 OR cardinality(@ids)>0 THEN min(date)
   WHEN @weeks>0 THEN @today::date - @weeks*7 + 1
   WHEN @months>0 THEN (@today::date - make_interval(months => @months))::date + 1
   ELSE nullif(@dateFrom,'')::date END AS lo,
 CASE WHEN @receipts>0 OR cardinality(@ids)>0 THEN max(date)
   ELSE least(@today::date,nullif(@dateTo,'')::date) END AS hi
 FROM recent
), spans AS (
 SELECT lo,hi,lo+(hi-lo+1)/2 AS mid FROM bounds WHERE hi>lo
), halves AS (
 SELECT currency,lo,mid,hi,
   count(*) FILTER (WHERE date<mid) AS n1,
   count(*) FILTER (WHERE date>=mid) AS n2,
   count(DISTINCT date) FILTER (WHERE date<mid) AS d1,
   count(DISTINCT date) FILTER (WHERE date>=mid) AS d2,
   coalesce(sum(total) FILTER (WHERE date<mid),0) AS a1,
   coalesce(sum(total) FILTER (WHERE date>=mid),0) AS a2
 FROM recent CROSS JOIN spans GROUP BY currency,lo,mid,hi
)
SELECT currency,kind,label,n,round(amount,2)::text,days FROM halves
CROSS JOIN LATERAL (VALUES
 (1,'period_first_total',lo::text || ' to ' || (mid-1)::text,n1,a1,d1),
 (2,'period_second_total',mid::text || ' to ' || hi::text,n2,a2,d2),
 (3,'period_second_minus_first','',n1+n2,a2-a1,d1+d2)
) metrics(pos,kind,label,n,amount,days)
WHERE pos<3 OR (n1>0 AND n2>0)
ORDER BY currency,pos`

const storeComparison = `WITH stores AS (
 SELECT currency,merchant_name,count(*) AS n,count(DISTINCT date) AS days,
   sum(total) AS amount,avg(total) AS basket,
   row_number() OVER (PARTITION BY currency ORDER BY sum(total) DESC,merchant_name) AS rank
 FROM recent GROUP BY currency,merchant_name
)
SELECT currency,kind,left(merchant_name,48),n,round(value,2)::text,days FROM stores
CROSS JOIN LATERAL (VALUES
 (1,'store_total',amount),(2,'store_mean_receipt',basket)
) metrics(pos,kind,value)
WHERE rank<=9 ORDER BY rank,currency,pos`

// The sum of successive gaps between distinct dates is last minus first.
const frequencyComparison = `WITH frequency AS (
 SELECT currency,count(*) AS n,count(DISTINCT date) AS days,avg(total) AS basket,
   max(date)-min(date) AS span FROM recent GROUP BY currency
)
SELECT currency,kind,'',n,round(value,2)::text,days FROM frequency
CROSS JOIN LATERAL (VALUES
 (1,'mean_receipt',basket),(2,'mean_gap_days',span::numeric/nullif(days-1,0))
) metrics(pos,kind,value)
WHERE value IS NOT NULL ORDER BY currency,pos`

// Exclude refunds and zero totals. Average both central observations for
// even samples without converting prices to double precision.
const unusualComparison = `WITH positive AS (
 SELECT currency,date,total,merchant_name,
   row_number() OVER (PARTITION BY currency ORDER BY total,id) AS pos,
   count(*) OVER (PARTITION BY currency) AS n
 FROM recent WHERE total>0
), baseline AS (
 SELECT currency,n,count(DISTINCT date) AS days,
   avg(total) FILTER (WHERE pos BETWEEN (n+1)/2 AND (n+2)/2) AS median
 FROM positive WHERE n>=5 GROUP BY currency,n
), evidence AS (
 SELECT currency,'median_positive_receipt' AS kind,'' AS label,n,median AS amount,days,0 AS rank
 FROM baseline
 UNION ALL
 SELECT currency,'high_receipt',left(merchant_name,48),1,total,1,
   row_number() OVER (PARTITION BY currency ORDER BY total DESC,pos)
 FROM positive JOIN baseline USING (currency) WHERE total>3*median
)
SELECT currency,kind,label,n,round(amount,2)::text,days FROM evidence
WHERE rank<=9 ORDER BY rank,currency`
