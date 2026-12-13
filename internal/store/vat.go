package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/tendstead/vision-bill/internal/domain"
)

// DE is the built-in profile. The application currently has no profile selector.
const vatProfile = "DE"

// ErrPendingVAT indicates that a receipt still has VAT decisions to review.
var ErrPendingVAT = errors.New("Resolve VAT rates before verifying this receipt")

const knownVATSQL = `SELECT rate FROM vat_profile_rates WHERE profile = $1
	UNION SELECT rate FROM user_vat_profile_rates WHERE profile = $1 AND user_id = $2::uuid`

type vatQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func vatRates(ctx context.Context, db vatQuerier, owner *string) (active, archived []decimal.Decimal, err error) {
	rows, err := db.Query(ctx, `SELECT rates.rate::text, archive.rate IS NOT NULL
		FROM (`+knownVATSQL+`) rates
		LEFT JOIN user_archived_vat_rates archive
			ON archive.user_id = $2::uuid AND archive.profile = $1 AND archive.rate = rates.rate
		ORDER BY rates.rate DESC`, vatProfile, owner)
	if err != nil {
		return nil, nil, err
	}
	var raw string
	var isArchived bool
	_, err = pgx.ForEachRow(rows, []any{&raw, &isArchived}, func() error {
		rate, err := decimal.NewFromString(raw)
		if err != nil {
			return err
		}
		if isArchived {
			archived = append(archived, rate)
		} else {
			active = append(active, rate)
		}
		return nil
	})
	return active, archived, err
}

func validVATRate(rate *decimal.Decimal) bool {
	return rate != nil && !rate.IsNegative() && !rate.GreaterThan(decimal.NewFromInt(1)) &&
		rate.Equal(domain.Rate(*rate))
}

// SetVATRateArchived changes a known rate's availability for one user's profile.
func (s *Store) SetVATRateArchived(ctx context.Context, userID string, rate *decimal.Decimal, archived bool) error {
	if !validVATRate(rate) {
		return &ValidationError{"Enter a decimal VAT rate from 0 to 1 with up to four decimal places"}
	}
	if !archived {
		_, err := s.Pool.Exec(ctx, `DELETE FROM user_archived_vat_rates
			WHERE profile = $1 AND user_id = $2::uuid AND rate = $3::numeric`, vatProfile, userID, rate.String())
		return err
	}
	tag, err := s.Pool.Exec(ctx, `INSERT INTO user_archived_vat_rates (profile, user_id, rate)
		SELECT $1, $2::uuid, rate FROM (`+knownVATSQL+`) rates WHERE rate = $3::numeric
		ON CONFLICT (user_id, profile, rate) DO UPDATE SET rate = EXCLUDED.rate`, vatProfile, userID, rate.String())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return &ValidationError{"Choose a known VAT rate"}
	}
	return nil
}

// reviewProfileOwner limits access to user-saved rates to the receipt owner.
func reviewProfileOwner(owner *string, sc Scope) *string {
	if owner != nil && *owner == sc.UserID {
		return owner
	}
	return nil
}

func containsRate(rates []decimal.Decimal, rate decimal.Decimal) bool {
	for _, known := range rates {
		if known.Equal(rate) {
			return true
		}
	}
	return false
}

func classifyExtractedVAT(taxes []domain.TaxLine, known []decimal.Decimal) ([]domain.TaxLine, bool) {
	out := append([]domain.TaxLine(nil), taxes...)
	needsReview := false
	for i := range out {
		tax := &out[i]
		if tax.OriginalName == nil {
			continue
		}
		if tax.Rate != nil {
			rate := domain.Rate(*tax.Rate)
			tax.Name = domain.VATLabel(rate)
			if !containsRate(known, rate) {
				tax.VATReview = "unfamiliar"
			}
		}
		needsReview = needsReview || tax.VATReview != ""
	}
	return out, needsReview
}

// ReviewVAT applies an explicit decision to one pending row. Remembering a rate
// and confirming the row happen in the same transaction.
func (s *Store) ReviewVAT(ctx context.Context, receiptID, taxID, action string, correction *decimal.Decimal, sc Scope) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		args := []any{receiptID}
		var owner *string
		err := tx.QueryRow(ctx, `SELECT user_id::text FROM receipts WHERE id = $1::uuid`+
			scopeClause(sc, &args, "user_id")+` FOR UPDATE`, args...).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var existing, review *string
		err = tx.QueryRow(ctx, `SELECT rate::text, vat_review FROM taxes WHERE receipt_id = $1::uuid AND id = $2::uuid`,
			receiptID, taxID).Scan(&existing, &review)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if review == nil {
			return &ValidationError{"This tax row has no pending VAT review"}
		}

		var rate decimal.Decimal
		var nextReview *string
		switch action {
		case "unknown":
			if existing != nil || correction != nil {
				return &ValidationError{"Only an unresolved VAT rate can be kept unknown"}
			}
			_, err := tx.Exec(ctx, `UPDATE taxes SET vat_review = NULL WHERE id = $1::uuid`, taxID)
			return err
		case "use", "remember", "restore":
			if *review != "unfamiliar" || existing == nil || correction != nil {
				return &ValidationError{"Resolve the VAT rate first"}
			}
			rate, err = decimal.NewFromString(*existing)
			if err != nil {
				return err
			}
			if action != "use" && reviewProfileOwner(owner, sc) == nil {
				return &ValidationError{"Only the receipt owner can change their VAT profile"}
			}
			if action == "restore" {
				tag, err := tx.Exec(ctx, `DELETE FROM user_archived_vat_rates
					WHERE profile = $1 AND user_id = $2::uuid AND rate = $3::numeric`, vatProfile, sc.UserID, rate.String())
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return &ValidationError{"This VAT rate is no longer archived"}
				}
			}
			if action == "remember" {
				_, archived, err := vatRates(ctx, tx, owner)
				if err != nil {
					return err
				}
				if containsRate(archived, rate) {
					return &ValidationError{"Restore this VAT rate to use it in your profile"}
				}
				if _, err := tx.Exec(ctx, `INSERT INTO user_vat_profile_rates (user_id, profile, rate)
					VALUES ($1::uuid, $2, $3::numeric) ON CONFLICT DO NOTHING`, *owner, vatProfile, rate.String()); err != nil {
					return err
				}
			}
		case "correct", "resolve":
			if !validVATRate(correction) {
				return &ValidationError{"Enter a decimal VAT rate from 0 to 1 with up to four decimal places"}
			}
			rate = *correction
			known, _, err := vatRates(ctx, tx, reviewProfileOwner(owner, sc))
			if err != nil {
				return err
			}
			isKnown := containsRate(known, rate)
			if action == "correct" && !isKnown {
				return &ValidationError{"Choose a known VAT rate"}
			}
			if action == "resolve" && !isKnown {
				pending := "unfamiliar"
				nextReview = &pending
			}
		default:
			return &ValidationError{"Invalid VAT review action"}
		}
		_, err = tx.Exec(ctx, `UPDATE taxes SET name = $2, rate = $3::numeric, vat_review = $4 WHERE id = $1::uuid`,
			taxID, domain.VATLabel(rate), rate.String(), nextReview)
		return err
	})
}

// preserveTaxEvidence carries extraction metadata across receipt edits by row ID.
func preserveTaxEvidence(ctx context.Context, tx pgx.Tx, receiptID string, taxes []domain.TaxLine) error {
	seen := map[string]bool{}
	for i := range taxes {
		tax := &taxes[i]
		if tax.ID == nil {
			continue
		}
		if seen[*tax.ID] {
			return &ValidationError{"Duplicate tax row id"}
		}
		seen[*tax.ID] = true
		var review, raw, rate *string
		err := tx.QueryRow(ctx, `SELECT original_name, extracted_rate, vat_review, rate::text
			FROM taxes WHERE receipt_id = $1::uuid AND id = $2::uuid`, receiptID, *tax.ID).
			Scan(&tax.OriginalName, &raw, &review, &rate)
		if errors.Is(err, pgx.ErrNoRows) {
			return &ValidationError{"Tax row id does not belong to this receipt"}
		}
		if err != nil {
			return err
		}
		if raw != nil {
			tax.ExtractedRate = *raw
		}
		if review != nil {
			tax.VATReview = *review
			if (tax.Rate == nil) != (rate == nil) ||
				(rate != nil && domain.Rate(*tax.Rate).StringFixed(domain.RateScale) != *rate) {
				return &ValidationError{"Use VAT review to resolve this tax rate"}
			}
		}
	}
	return nil
}

// HasPendingVAT is used after the receipt's visibility has been checked.
func (s *Store) HasPendingVAT(ctx context.Context, receiptID string) (bool, error) {
	return hasPendingVAT(ctx, s.Pool, receiptID)
}

func hasPendingVAT(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, receiptID string) (bool, error) {
	var pending bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM taxes WHERE receipt_id = $1::uuid AND vat_review IS NOT NULL)`,
		receiptID).Scan(&pending)
	return pending, err
}
