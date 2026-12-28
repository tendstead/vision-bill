package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

const (
	// recentReadings is the number of latest reviewed receipts that are looked at.
	recentReadings = 5
	// manyCorrected is how many of them must have needed many corrections.
	manyCorrected = 2
)

// ReadingQuality tells how many of the latest reviewed receipts needed many
// corrections.
type ReadingQuality struct {
	Hint      bool `json:"hint"`
	Receipts  int  `json:"receipts"`
	Corrected int  `json:"corrected"`
}

// ReadingQuality looks at receipts read with the given default model since the
// last reset. Many corrections are at least two, for at least 10% of the rows.
// Receipts that skipped the review only count once somebody saved them.
func (s *Store) ReadingQuality(ctx context.Context, model string) (ReadingQuality, error) {
	var q ReadingQuality
	err := s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE corrections >= 2 AND corrections * 10 >= rows_read)
		FROM (SELECT r.corrections, r.rows_read FROM receipts r JOIN images i ON i.id = r.image_id
			WHERE i.analyzed_at > (SELECT reset_at FROM reading_quality)
				AND (i.model_id IS NULL OR i.model_id = $1)
				AND (r.rows_read IS NOT NULL OR (r.verified AND NOT i.bypass_review))
			ORDER BY i.analyzed_at DESC, r.id LIMIT $2) recent`, model, recentReadings).Scan(&q.Receipts, &q.Corrected)
	q.Hint = q.Corrected >= manyCorrected
	return q, err
}

// ResetReadingQuality starts the count again with the receipts read from now on.
func (s *Store) ResetReadingQuality(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `UPDATE reading_quality SET reset_at = now()`)
	return err
}

// readNumbers are the values of a receipt that count as corrections.
type readNumbers struct {
	total decimal.Decimal
	rows  []rowNumbers
}

type rowNumbers struct{ unitPrice, quantity, total, deposit decimal.Decimal }

func loadNumbers(ctx context.Context, tx pgx.Tx, receiptID string) (readNumbers, error) {
	var n readNumbers
	var total string
	if err := tx.QueryRow(ctx, `SELECT total::text FROM receipts WHERE id = $1::uuid`, receiptID).Scan(&total); err != nil {
		return n, err
	}
	n.total = decimal.RequireFromString(total)
	rows, err := tx.Query(ctx, `SELECT unit_price::text, quantity::text, total_price::text, deposit::text
		FROM line_items WHERE receipt_id = $1::uuid ORDER BY position`, receiptID)
	if err != nil {
		return n, err
	}
	defer rows.Close()
	for rows.Next() {
		var v [4]string
		if err := rows.Scan(&v[0], &v[1], &v[2], &v[3]); err != nil {
			return n, err
		}
		n.rows = append(n.rows, rowNumbers{decimal.RequireFromString(v[0]), decimal.RequireFromString(v[1]),
			decimal.RequireFromString(v[2]), decimal.RequireFromString(v[3])})
	}
	return n, rows.Err()
}

func recordCorrections(ctx context.Context, tx pgx.Tx, receiptID string, before readNumbers) error {
	after, err := loadNumbers(ctx, tx, receiptID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE receipts SET rows_read = COALESCE(rows_read, $2), corrections = corrections + $3
		WHERE id = $1::uuid`, receiptID, len(before.rows), countCorrections(before, after))
	return err
}

func (r rowNumbers) equal(o rowNumbers) bool {
	return r.unitPrice.Equal(o.unitPrice) && r.quantity.Equal(o.quantity) && r.total.Equal(o.total) && r.deposit.Equal(o.deposit)
}

func sumRows(rows []rowNumbers) rowNumbers {
	var sum rowNumbers
	for _, r := range rows {
		sum.unitPrice = r.unitPrice
		sum.quantity = sum.quantity.Add(r.quantity)
		sum.total = sum.total.Add(r.total)
		sum.deposit = sum.deposit.Add(r.deposit)
	}
	return sum
}

// countCorrections counts added, removed and changed rows and a changed total.
// Rows are compared by unit price, so combining identical rows, reordering and
// other names are no corrections.
func countCorrections(before, after readNumbers) int {
	byPrice := func(rows []rowNumbers) map[string][]rowNumbers {
		groups := map[string][]rowNumbers{}
		for _, r := range rows {
			key := r.unitPrice.String()
			groups[key] = append(groups[key], r)
		}
		return groups
	}
	olds, news := byPrice(before.rows), byPrice(after.rows)
	changed, removed, added := 0, 0, 0
	for price, o := range olds {
		n := news[price]
		delete(news, price)
		if len(n) == 0 {
			removed += len(o)
			continue
		}
		sumBefore, sumAfter := sumRows(o), sumRows(n)
		if sumBefore.equal(sumAfter) {
			continue
		}
		o, n = withoutEqualRows(o, n)
		if len(o) == 0 || len(n) == 0 {
			removed += len(o)
			added += len(n)
			continue
		}
		// Rows may have been combined and corrected at once; then the
		// quantity tells how much was wrong, not the number of rows.
		difference := int(sumBefore.quantity.Sub(sumAfter.quantity).Abs().Ceil().IntPart())
		changed += min(max(len(o), len(n)), max(1, difference))
	}
	for _, n := range news {
		added += len(n)
	}
	// A corrected unit price removes one row and adds another.
	count := changed + max(removed, added)
	if !before.total.Equal(after.total) {
		count++
	}
	return count
}

func withoutEqualRows(a, b []rowNumbers) (restA, restB []rowNumbers) {
	used := make([]bool, len(b))
outer:
	for _, x := range a {
		for i, y := range b {
			if !used[i] && x.equal(y) {
				used[i] = true
				continue outer
			}
		}
		restA = append(restA, x)
	}
	for i, y := range b {
		if !used[i] {
			restB = append(restB, y)
		}
	}
	return restA, restB
}
