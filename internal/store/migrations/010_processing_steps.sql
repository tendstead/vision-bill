CREATE TABLE processing_steps (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    image_id UUID NOT NULL REFERENCES images(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    data JSON NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ix_processing_steps_image_id ON processing_steps (image_id, id);
