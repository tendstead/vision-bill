package store

type PricePoint struct {
	Date  string `json:"date"`
	Price string `json:"price"`
	Store string `json:"store"`
}

// Count every transition but bound the dated examples sent to inference.
type PriceHistory struct {
	Up      int          `json:"up"`
	Down    int          `json:"down"`
	Flat    int          `json:"flat"`
	Percent string       `json:"percent"`
	Points  []PricePoint `json:"points"`
}

const priceComparison = `WITH purchases AS (
 SELECT r.id, currency, date, trim(regexp_replace(merchant_name,'[[:space:]]+',' ','g')) AS shop,
   ` + habitItem + ` AS product,
   coalesce(nullif(@alias,''),trim(regexp_replace(li.description,'[[:space:]]+',' ','g'))) AS display_name,
   quantity, quantity * unit_price AS cost
 FROM recent r JOIN line_items li ON li.receipt_id=r.id
 WHERE quantity>0 AND unit_price>0 AND total_price>0
   AND ` + habitMatch + ` AND strpos(lower(li.description),lower(@product))>0
 ), products AS (
 SELECT currency, product, min(display_name) AS label, min(date) AS first_day, max(date) AS last_day,
   count(DISTINCT id) AS n, count(DISTINCT date) AS days,
   count(DISTINCT nullif(lower(shop),'')) AS shops
 FROM purchases WHERE product<>''
 GROUP BY currency, product
 ), ranked AS (
 SELECT *, row_number() OVER priority AS rank_no,
   count(*) FILTER (WHERE days>1) OVER priority AS trend_rank,
   count(*) FILTER (WHERE shops>1) OVER priority AS pair_rank
 FROM products WHERE days>1 OR shops>1
 WINDOW priority AS (PARTITION BY currency ORDER BY (days>1 AND shops>1) DESC, days DESC, n DESC, product)
 ), daily AS (
 SELECT currency, product, date, CASE WHEN count(DISTINCT lower(shop))=1 THEN min(shop) ELSE '' END AS merchant, count(DISTINCT id) AS receipts, round(sum(cost)/sum(quantity),4) AS price
 FROM purchases JOIN ranked USING (currency,product)
 WHERE days>1 AND trend_rank<=8
 GROUP BY currency, product, date
 ), steps AS (
 SELECT *,lag(price) OVER series AS prev, row_number() OVER series AS seq
 FROM daily WINDOW series AS (PARTITION BY currency,product ORDER BY date)
 ), trends AS (
 SELECT currency,product,
   count(*) FILTER (WHERE price>prev) AS up,
   count(*) FILTER (WHERE price<prev) AS down,
   count(*) FILTER (WHERE price=prev) AS flat,
   jsonb_agg(jsonb_build_object('date',date,'price',price::text,'store',merchant) ORDER BY date)
     FILTER (WHERE seq<=6 OR seq>days-6) AS points
 FROM steps JOIN ranked USING (currency,product) GROUP BY currency,product
 ), stores AS (
 SELECT currency, product, min(shop) AS merchant, count(DISTINCT id) AS receipts,
   count(DISTINCT date) AS shopping_days, round(sum(cost)/sum(quantity),4) AS price,
   row_number() OVER (PARTITION BY currency,product ORDER BY count(DISTINCT date) DESC,
     count(DISTINCT id) DESC, lower(shop)) AS pos
 FROM purchases JOIN ranked USING (currency,product)
 WHERE shops>1 AND pair_rank<=4 AND shop<>''
 GROUP BY currency, product, lower(shop)
 ), metrics AS (
 SELECT r.currency, r.rank_no, r.label, v.*,
   CASE WHEN v.kind='unit_price_change' THEN jsonb_build_object(
     'up',t.up,'down',t.down,'flat',t.flat,'points',t.points,
     'percent',round(100*(b.price-a.price)/a.price,2)::text) END AS history
 FROM ranked r
 JOIN trends t USING (currency,product)
 JOIN daily a USING (currency,product)
 JOIN daily b USING (currency,product)
 CROSS JOIN LATERAL (VALUES
   (1,'first_day_unit_price',' | '||to_char(first_day,'DD Mon ''YY'),a.receipts,a.price,1),
   (2,'last_day_unit_price',' | '||to_char(last_day,'DD Mon ''YY'),b.receipts,b.price,1),
   (3,'unit_price_change','',r.n,b.price-a.price,r.days)
 ) v(pos,kind,suffix,receipts,amount,shopping_days)
 WHERE a.date=first_day AND b.date=last_day
 UNION ALL
 SELECT currency,rank_no,label,3+pos,'store_unit_price',' | '||merchant,receipts,price,shopping_days,NULL
 FROM stores JOIN ranked USING (currency,product) WHERE @exact OR pos<=2
 )
 SELECT currency,kind,label||suffix,receipts,amount::text,shopping_days,history
 FROM metrics ORDER BY rank_no, currency, pos`
