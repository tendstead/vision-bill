package store

// Match case and whitespace variants conservatively. Preserve punctuation,
// sizes and quantities in product names. Product numbers disambiguate labels
// shortened for inference. Store numbers are local to each product.
const priceComparison = `WITH purchases AS (
 SELECT r.id, currency, date, trim(regexp_replace(merchant_name,'[[:space:]]+',' ','g')) AS shop,
   lower(trim(regexp_replace(li.description,'[[:space:]]+',' ','g'))) AS product,
   quantity, quantity * unit_price AS cost
 FROM recent r JOIN line_items li ON li.receipt_id=r.id
 WHERE quantity>0 AND unit_price>0 AND total_price>0
   AND strpos(lower(li.description),lower(@product))>0
 ), products AS (
 SELECT currency, product, min(date) AS first_day, max(date) AS last_day,
   count(DISTINCT id) AS n, count(DISTINCT date) AS days,
   count(DISTINCT nullif(lower(shop),'')) AS shops
 FROM purchases WHERE product<>''
 GROUP BY currency, product
 ), ranked AS (
 SELECT *, 'P'||row_number() OVER priority||' '||left(product,48) AS label,
   count(*) FILTER (WHERE days>1) OVER priority AS trend_rank,
   count(*) FILTER (WHERE shops>1) OVER priority AS pair_rank
 FROM products WHERE days>1 OR shops>1
 WINDOW priority AS (PARTITION BY currency ORDER BY (days>1 AND shops>1) DESC, days DESC, n DESC, product)
 ), endpoints AS (
 SELECT currency, product, date, count(DISTINCT id) AS receipts, round(sum(cost)/sum(quantity),4) AS price
 FROM purchases JOIN ranked USING (currency,product)
 WHERE days>1 AND trend_rank<=8 AND date IN (first_day,last_day)
 GROUP BY currency, product, date
 ), stores AS (
 SELECT currency, product, min(shop) AS merchant, count(DISTINCT id) AS receipts,
   count(DISTINCT date) AS shopping_days, round(sum(cost)/sum(quantity),4) AS price,
   row_number() OVER (PARTITION BY currency,product ORDER BY count(DISTINCT date) DESC,
     count(DISTINCT id) DESC, lower(shop)) AS pos
 FROM purchases JOIN ranked USING (currency,product)
 WHERE shops>1 AND pair_rank<=4 AND shop<>''
 GROUP BY currency, product, lower(shop)
 ), metrics AS (
 SELECT r.currency, r.label, v.*
 FROM ranked r
 JOIN endpoints a USING (currency,product)
 JOIN endpoints b USING (currency,product)
 CROSS JOIN LATERAL (VALUES
   (1,'first_day_unit_price',' | '||to_char(first_day,'DD Mon ''YY'),a.receipts,a.price,1),
   (2,'last_day_unit_price',' | '||to_char(last_day,'DD Mon ''YY'),b.receipts,b.price,1),
   (3,'unit_price_change','',r.n,b.price-a.price,r.days)
 ) v(pos,kind,suffix,receipts,amount,shopping_days)
 WHERE a.date=first_day AND b.date=last_day
 UNION ALL
 SELECT currency,label,3+pos,'store_unit_price',' | S'||pos||' '||left(merchant,48),receipts,price,shopping_days
 FROM stores JOIN ranked USING (currency,product) WHERE pos<=2
 )
 SELECT currency,kind,label||suffix,receipts,amount::text,shopping_days
 FROM metrics ORDER BY split_part(label,' ',1), currency, pos`
