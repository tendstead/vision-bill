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

const knownVATSQL = `SELECT rate FROM user_vat_profile_rates WHERE profile = $1 AND user_id = $2::uuid`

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
	pending := false
	for i := range out {
		t := &out[i]
		label := t.Name
		if t.OriginalName != nil {
			label = *t.OriginalName
		}
		explicit := domain.IsVAT(label)
		if !explicit && !domain.GenericTax(label) && !domain.IsVAT(t.Name) {
			t.Kind = "other"
			t.VATReview = ""
			continue
		}
		t.OriginalName = &label
		printed, bad := domain.PrintedVAT(label)
		switch {
		case !explicit || bad || (printed != nil && t.Rate != nil && !printed.Equal(*t.Rate)):
			t.VATReview = "ambiguous"
		case t.Rate == nil:
			if t.VATReview == "" {
				t.VATReview = "missing"
			}
		case !validVATRate(t.Rate):
			t.VATReview = "ambiguous"
		case !containsRate(known, *t.Rate):
			t.VATReview = "unfamiliar"
		}
		if t.Rate != nil && !validVATRate(t.Rate) {
			t.Rate = nil
		}
		if t.Rate != nil && (t.VATReview == "" || t.VATReview == "unfamiliar") {
			t.Name = domain.VATLabel(*t.Rate)
		}
		t.Kind = "registered"
		if t.VATReview != "" {
			t.Kind = "pending"
			pending = true
		}
	}
	return out, pending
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
		var existing, review, original *string
		err = tx.QueryRow(ctx, `SELECT rate::text, vat_review,original_name FROM taxes WHERE receipt_id = $1::uuid AND id = $2::uuid`,
			receiptID, taxID).Scan(&existing, &review, &original)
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
		case "delete":
			_, err := tx.Exec(ctx, `DELETE FROM taxes WHERE id=$1`, taxID)
			return err
		case "other":
			if original == nil || domain.IsVAT(*original) {
				return &ValidationError{"Correct VAT through review"}
			}
			_, err := tx.Exec(ctx, `UPDATE taxes SET tax_kind='other',name=original_name,vat_review=NULL WHERE id=$1`, taxID)
			return err
		case "unknown":
			if existing != nil || correction != nil {
				return &ValidationError{"Only an unresolved VAT rate can be kept unknown"}
			}
			_, err := tx.Exec(ctx, `UPDATE taxes SET tax_kind='exception', vat_review = NULL WHERE id = $1::uuid`, taxID)
			return err
		case "use", "remember", "restore":
			if *review != "unfamiliar" || existing == nil || correction != nil {
				return &ValidationError{"Resolve the VAT rate first"}
			}
			rate, err = decimal.NewFromString(*existing)
			if err != nil {
				return err
			}
			if !validVATRate(&rate) {
				return &ValidationError{"Resolve the VAT rate first"}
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
			known, _, err := vatRates(ctx, tx, owner)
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
		kind := "registered"
		if action == "use" {
			kind = "exception"
		} else if nextReview != nil {
			kind = "pending"
		} else if owner == nil {
			return &ValidationError{"No VAT profile"}
		}
		_, err = tx.Exec(ctx, `UPDATE taxes SET name = $2, rate = $3::numeric, vat_review = $4,tax_kind=$5,vat_owner=CASE WHEN $5='registered' THEN $6::uuid END WHERE id = $1::uuid`,
			taxID, domain.VATLabel(rate), rate.String(), nextReview, kind, owner)
		return err
	})
}

// Restore evidence from the locked receipt, never from client metadata.
func preserveTaxEvidence(ctx context.Context, tx pgx.Tx, receiptID string, owner *string, taxes []domain.TaxLine) error {
	active, _, err := vatRates(ctx, tx, owner)
	if err != nil {
		return err
	}
	type storedTax struct {
		ID, Kind, Name      string
		Rate, Original      *string
		Raw, Review, Amount string
	}
	rows, err := tx.Query(ctx, `SELECT id::text,tax_kind,name,rate::text,original_name,
 coalesce(extracted_rate,''),coalesce(vat_review,''),amount::text
 FROM taxes WHERE receipt_id=$1`, receiptID)
	if err != nil {
		return err
	}
	previous, err := pgx.CollectRows(rows, pgx.RowToStructByPos[storedTax])
	if err != nil {
		return err
	}
	pending := 0
	byID := map[string]storedTax{}
	for _, old := range previous {
		byID[old.ID] = old
		if old.Kind == "pending" {
			pending++
		}
	}
	for i := range taxes {
		t := &taxes[i]
		var old storedTax
		if t.ID != nil {
			var ok bool
			old, ok = byID[*t.ID]
			if !ok {
				return &ValidationError{"Invalid or duplicate tax row id"}
			}
			delete(byID, *t.ID)
		} else if t.Kind == "" && domain.IsVAT(t.Name) && t.Rate != nil {
			// Legacy clients may echo a canonical row without its id. Only carry
			// evidence forward when the match is unique and unchanged.
			for _, candidate := range previous {
				if candidate.Kind == "registered" && candidate.Name == t.Name && candidate.Rate != nil && t.Rate.Equal(decimal.RequireFromString(*candidate.Rate)) && t.Amount.Equal(decimal.RequireFromString(candidate.Amount)) {
					if old.ID != "" {
						return &ValidationError{"Send tax row ids for duplicate VAT rates"}
					}
					old = candidate
				}
			}
			if old.ID != "" {
				if _, ok := byID[old.ID]; !ok {
					return &ValidationError{"Duplicate tax row id"}
				}
				t.ID = &old.ID
				delete(byID, old.ID)
			}
		}
		kind, name, rate := old.Kind, old.Name, old.Rate
		t.OriginalName, t.ExtractedRate, t.VATReview = old.Original, old.Raw, old.Review
		same := rate == nil && t.Rate == nil || rate != nil && t.Rate != nil && t.Rate.Equal(decimal.RequireFromString(*rate))
		if kind == "pending" {
			if !same || !t.Amount.Equal(decimal.RequireFromString(old.Amount)) || name != t.Name || (t.Kind != "" && t.Kind != kind) {
				return &ValidationError{"Resolve pending VAT through review"}
			}
			pending--
			t.Kind = kind
			continue
		}
		if kind == "exception" && same && name == t.Name && (t.Kind == "" || t.Kind == kind) {
			t.Kind = kind
			continue
		}
		if t.Kind == "" {
			if kind == "registered" || kind == "exception" || domain.IsVAT(t.Name) {
				t.Kind = "registered"
			} else if domain.GenericTax(t.Name) && kind != "other" {
				return &ValidationError{"Choose VAT or other tax"}
			} else {
				t.Kind = "other"
			}
		}
		switch t.Kind {
		case "other":
			if domain.IsVAT(t.Name) {
				return &ValidationError{"Select a registered VAT rate"}
			}
		case "registered":
			if owner == nil || !validVATRate(t.Rate) || !(kind == "registered" && same || containsRate(active, *t.Rate)) {
				return &ValidationError{"Select an active VAT rate"}
			}
			if printed, bad := domain.PrintedVAT(t.Name); bad || printed != nil && !printed.Equal(*t.Rate) {
				return &ValidationError{"VAT label conflicts with rate"}
			}
			t.Name = domain.VATLabel(*t.Rate)
		default:
			return &ValidationError{"Invalid tax classification"}
		}
	}
	if pending != 0 {
		return &ValidationError{"Explicitly resolve or delete pending VAT rows"}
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
