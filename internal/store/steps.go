package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/tendstead/vision-bill/internal/domain"
)

// AddProcessingStep appends one step to the processing record of a submission.
func (s *Store) AddProcessingStep(ctx context.Context, imageID, name string, data json.RawMessage) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO processing_steps (image_id, name, data) VALUES ($1::uuid, $2, $3::json)`,
		imageID, name, string(data))
	return err
}

// ListProcessingSteps returns the recorded steps of a submission in order.
func (s *Store) ListProcessingSteps(ctx context.Context, imageID string) ([]domain.ProcessingStep, error) {
	rows, err := s.Pool.Query(ctx, `SELECT name, data::text, created_at FROM processing_steps
		WHERE image_id = $1::uuid ORDER BY id`, imageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ProcessingStep{}
	for rows.Next() {
		var step domain.ProcessingStep
		var data string
		var created time.Time
		if err := rows.Scan(&step.Name, &data, &created); err != nil {
			return nil, err
		}
		step.Data, step.CreatedAt = json.RawMessage(data), *ts(&created)
		out = append(out, step)
	}
	return out, rows.Err()
}

// HasProcessingSteps reports whether a submission was processed in test mode.
func (s *Store) HasProcessingSteps(ctx context.Context, imageID string) (bool, error) {
	var found bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM processing_steps WHERE image_id = $1::uuid)`, imageID).Scan(&found)
	return found, err
}
