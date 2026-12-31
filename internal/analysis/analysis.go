// Package analysis runs model extraction for stored submissions and drains
// the durable queue of pending images in the background.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/tendstead/vision-bill/internal/config"
	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/files"
	"github.com/tendstead/vision-bill/internal/llm"
	"github.com/tendstead/vision-bill/internal/store"
)

// DefaultInferenceSlots bounds concurrent model calls (uploads, the worker and
// benchmarks share the same slots) so a busy server cannot flood the model host.
const DefaultInferenceSlots = 2

// suggestEditTimeout bounds the model calls for one photo: the user is waiting.
const suggestEditTimeout = time.Minute

// TimedOutMessage is stored with a submission whose analysis timed out.
const TimedOutMessage = "The LLM request timed out. The image stays queued and is retried automatically with increasing delays."

// Service wires extraction to storage.
type Service struct {
	Store    func() *store.Store
	Files    *files.Service
	Provider llm.Provider
	Config   *config.Holder
	Log      *slog.Logger

	gateOnce sync.Once
	gate     chan struct{}
}

// Inference runs fn while holding an inference slot; it returns ctx.Err()
// when no slot becomes free before ctx ends.
func (s *Service) Inference(ctx context.Context, fn func(context.Context) error) error {
	s.gateOnce.Do(func() { s.gate = make(chan struct{}, DefaultInferenceSlots) })
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
		return fn(ctx)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Tags returns the tag vocabulary for the prompt (empty when the DB is down).
func (s *Service) Tags(ctx context.Context) []string {
	st := s.Store()
	if st == nil {
		return nil
	}
	tags, err := st.ListTags(ctx)
	if err != nil {
		s.log().Warn("could not load tag vocabulary", "err", err)
		return nil
	}
	return tags
}

// LoadImages reads the photos from disk, converting HEIC/HEIF for the model.
func (s *Service) LoadImages(ctx context.Context, parts []domain.ImagePart) ([]llm.Image, error) {
	out := make([]llm.Image, 0, len(parts))
	for _, p := range parts {
		data, err := os.ReadFile(p.ImagePath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("Image not found at: %s", p.ImagePath)
			}
			return nil, err
		}
		data, mt, err := s.Files.ForModel(ctx, data)
		if err != nil {
			return nil, err
		}
		out = append(out, llm.Image{Name: p.ImagePath, MediaType: mt, Data: data})
	}
	return out, nil
}

// Analyse extracts a receipt from the photos within the configured deadline.
// Deadline expiry is reported as *llm.TimeoutError. In test mode the processing
// steps are stored with the submission imageID.
func (s *Service) Analyse(ctx context.Context, imageID, model string, parts []domain.ImagePart) (*domain.Receipt, error) {
	// The deadline covers loading and the model calls but not the wait for an
	// inference slot: a busy server must delay an analysis, never time it out.
	var receipt *domain.Receipt
	record := s.recorder(ctx, imageID)
	var started time.Time
	err := s.Inference(ctx, func(ctx context.Context) error {
		started = time.Now()
		ctx, cancel := context.WithTimeout(ctx, s.Provider.Timeout())
		defer cancel()
		images, err := s.LoadImages(ctx, parts)
		if err != nil {
			return err
		}
		a, err := llm.Analyse(ctx, s.Provider, model, images, s.Tags(ctx), llm.PromptOptions{}, llm.ChatOptions{Step: record})
		if err != nil {
			return err
		}
		receipt = a.Receipt
		return nil
	})
	elapsed := time.Since(started)
	if err != nil {
		err = s.mapErr(err)
	}
	if !started.IsZero() && imageID != "" {
		s.recordTiming(ctx, imageID, elapsed, err)
	}
	if err != nil {
		if record != nil {
			record("failed", map[string]any{"error": err.Error()})
		}
		return nil, err
	}
	return receipt, nil
}

// SuggestEdit proposes how to turn and crop a photo before it is uploaded.
func (s *Service) SuggestEdit(ctx context.Context, model string, preview []byte) (llm.PhotoEdit, error) {
	var edit llm.PhotoEdit
	err := s.Inference(ctx, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, suggestEditTimeout)
		defer cancel()
		var err error
		edit, err = llm.SuggestEdit(ctx, s.Provider, model, preview)
		return err
	})
	return edit, err
}

func (s *Service) mapErr(err error) error {
	if llm.IsTimeout(err) {
		return llm.NewTimeoutError()
	}
	return err
}

// ChooseModel prefers the requested model, then the configured one, then the
// first available vision model. It returns "" when none is available.
func ChooseModel(models []llm.ModelInfo, requested *string, configured string) string {
	has := func(id string) bool {
		for _, m := range models {
			if m.ID == id {
				return true
			}
		}
		return false
	}
	switch {
	case requested != nil && *requested != "" && has(*requested):
		return *requested
	case has(configured):
		return configured
	case len(models) > 0:
		return models[0].ID
	}
	return ""
}

// MovePermanent moves all photos of a submission from temporary to permanent
// storage and records the new paths. It is safe to repeat after a partial run.
func (s *Service) MovePermanent(ctx context.Context, st *store.Store, img *domain.ImageRow, receiptID string) error {
	if img.ImagePath != nil && *img.ImagePath != "" {
		path, thumb, err := s.Files.StorePerm(*img.ImagePath, receiptID, true)
		if err != nil {
			return err
		}
		if path != "" {
			if err := st.UpdateImagePath(ctx, img.ID, path); err != nil {
				return err
			}
		}
		if thumb != "" {
			if err := st.UpdateImageThumbnailPath(ctx, img.ID, thumb); err != nil {
				return err
			}
		}
	}
	if len(img.AdditionalImages) == 0 {
		return nil
	}
	parts := append([]domain.ImagePart(nil), img.AdditionalImages...)
	for i := range parts {
		path, thumb, err := s.Files.StorePerm(parts[i].ImagePath, receiptID, false)
		if err != nil {
			return err
		}
		if path != "" {
			parts[i].ImagePath = path
		}
		if thumb != "" {
			parts[i].ThumbnailPath = &thumb
		}
		if err := st.UpdateAdditionalImages(ctx, img.ID, parts); err != nil {
			return err
		}
	}
	return nil
}

// DeleteFiles removes every photo (and thumbnail) of a submission.
func (s *Service) DeleteFiles(img *domain.ImageRow) {
	for _, p := range img.Parts() {
		if p.ImagePath != "" {
			s.Files.Delete(p.ImagePath)
		}
	}
}

// recordTiming is best effort. A statistics outage must never cause a retry.
func (s *Service) recordTiming(ctx context.Context, id string, elapsed time.Duration, err error) {
	st := s.Store()
	if st == nil {
		return
	}
	outcome := "analyzed"
	var timeout *llm.TimeoutError
	var unreadable *llm.UnreadableError
	switch {
	case errors.As(err, &timeout):
		outcome = "timed_out"
	case errors.As(err, &unreadable):
		outcome = "unreadable"
	case errors.Is(err, context.Canceled):
		outcome = "cancelled"
	case err != nil:
		outcome = "failed"
	}
	measure, cancel := context.WithTimeout(context.WithoutCancel(ctx), 250*time.Millisecond)
	defer cancel()
	if st.RecordAnalysis(measure, id, outcome, elapsed) != nil {
		s.log().Warn("Could not save analysis timing")
	}
}
