package analysis

import (
	"context"
	"encoding/json"
	"time"

	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/store"
)

// recordTimeout bounds one write of the processing record.
const recordTimeout = 5 * time.Second

// recorder returns the function that stores the processing steps of a
// submission, or nil unless test mode is on.
func (s *Service) recorder(ctx context.Context, imageID string) func(name string, data any) {
	st := s.Store()
	if st == nil || !s.Config.Get().LLM.TestMode {
		return nil
	}
	return func(name string, data any) {
		// The steps of a timed out analysis matter most, so its deadline does not
		// apply here. A failed write must not fail the analysis.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
		defer cancel()
		raw, err := json.Marshal(data)
		if err == nil {
			err = st.AddProcessingStep(ctx, imageID, name, raw)
		}
		if err != nil {
			s.log().Warn("could not record processing step", "image", imageID, "step", name, "err", err)
		}
	}
}

// RecordReceipt adds the current state of a stored receipt to its processing
// record. Receipts that were not analysed in test mode have no record.
func (s *Service) RecordReceipt(ctx context.Context, name, receiptID string) {
	if !s.Config.Get().LLM.TestMode {
		return
	}
	st := s.Store()
	if st == nil {
		return
	}
	warn := func(err error) {
		s.log().Warn("could not record receipt state", "receipt", receiptID, "step", name, "err", err)
	}
	d, err := st.ReceiptDetails(ctx, receiptID, store.Scope{CanSeeAll: true})
	if err != nil {
		warn(err)
		return
	}
	if d == nil || d.Receipt.ImageID == nil {
		return
	}
	started, err := st.HasProcessingSteps(ctx, *d.Receipt.ImageID)
	if err != nil {
		warn(err)
		return
	}
	if started {
		s.recorder(ctx, *d.Receipt.ImageID)(name, domain.SnapshotStored(d))
	}
}
