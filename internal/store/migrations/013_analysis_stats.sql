-- Minimal timing samples for the rolling performance summary. The private
-- submission key supports deletion and distinguishing retries from submissions.
CREATE TABLE analysis_samples (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    image_id uuid NOT NULL REFERENCES images(id) ON DELETE CASCADE,
    completed_at timestamptz NOT NULL DEFAULT now(),
    outcome text NOT NULL CHECK (outcome IN ('analyzed','failed','timed_out','unreadable','cancelled')),
    duration_ms bigint NOT NULL CHECK (duration_ms >= 0)
);
CREATE INDEX analysis_samples_completed ON analysis_samples(completed_at);
CREATE INDEX analysis_samples_image ON analysis_samples(image_id);
