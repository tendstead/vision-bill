package store

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/tendstead/vision-bill/internal/domain"
)

// backfillVAT runs under the migration lock. Read in bounded batches so updates
// never run on a connection with an open result set.
func backfillVAT(ctx context.Context, tx pgx.Tx) error {
	type legacy struct {
		ID                                 string
		Owner                              *string
		Name, Label, Raw, Review, Evidence string
	}
	var cursor *string
	mapped, unresolved := 0, 0
	for {
		rows, err := tx.Query(ctx, `SELECT t.id::text,r.user_id::text,t.name,coalesce(t.original_name,t.name),
 coalesce(t.rate::text,''),coalesce(t.vat_review,''),coalesce(t.extracted_rate,'') FROM taxes t JOIN receipts r ON r.id=t.receipt_id
 WHERE ($1::uuid IS NULL OR t.id>$1) ORDER BY t.id LIMIT 500`, cursor)
		if err != nil {
			return err
		}
		batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[legacy])
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		cursor = &batch[len(batch)-1].ID
		for _, row := range batch {
			if !domain.IsVAT(row.Label) && !domain.IsVAT(row.Name) && !domain.GenericTax(row.Label) && row.Review == "" {
				continue
			}
			rate, _, issue := domain.ExtractedTaxRate(row.Raw, row.Label)
			if row.Raw == "" && domain.IsVAT(row.Label) {
				if printed, bad := domain.PrintedVAT(row.Label); !bad && printed != nil {
					rate, issue = printed, ""
				}
			}
			var known []decimal.Decimal
			if row.Owner != nil {
				active, archived, err := vatRates(ctx, tx, row.Owner)
				if err != nil {
					return err
				}
				known = append(active, archived...)
			}
			classified, _ := classifyExtractedVAT([]domain.TaxLine{{Name: row.Name, OriginalName: &row.Label, Rate: rate, VATReview: issue}}, known)
			t := classified[0]
			if printed, bad := domain.PrintedVAT(row.Name); bad || printed != nil && rate != nil && !printed.Equal(*rate) {
				t.VATReview = "ambiguous"
			}
			if row.Evidence != "" {
				evidence, _, problem := domain.ExtractedTaxRate(row.Evidence, row.Label)
				if problem != "" || rate == nil || !rate.Equal(*evidence) {
					t.VATReview = "ambiguous"
				}
			}
			if row.Review != "" && t.VATReview != "ambiguous" {
				t.VATReview = row.Review
			}
			if t.VATReview == "" && t.Kind == "registered" {
				_, err = tx.Exec(ctx, `UPDATE taxes SET tax_kind='registered',vat_owner=$2,original_name=coalesce(original_name,name),
 extracted_rate=coalesce(extracted_rate,rate::text),rate=$3::numeric,name=$4 WHERE id=$1`, row.ID, row.Owner, rate.String(), t.Name)
				mapped++
			} else {
				if t.VATReview == "" || row.Raw == "" && t.VATReview == "unfamiliar" || row.Raw != "" && (rate == nil || !rate.Equal(decimal.RequireFromString(row.Raw))) {
					t.VATReview = "ambiguous"
				}
				_, err = tx.Exec(ctx, `UPDATE taxes SET tax_kind='pending',original_name=coalesce(original_name,name),
 extracted_rate=coalesce(extracted_rate,rate::text),vat_review=$2 WHERE id=$1`, row.ID, t.VATReview)
				unresolved++
			}
			if err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `ALTER TABLE taxes ADD CHECK ((tax_kind='pending') = (vat_review IS NOT NULL))`)
	if err == nil {
		slog.Info("VAT migration", "mapped", mapped, "unresolved", unresolved)
	}
	return err
}
