-- Counts only, no receipt contents: rows the model returned (NULL until the
-- first save) and how many values had to be corrected.
ALTER TABLE receipts ADD COLUMN rows_read integer,
    ADD COLUMN corrections integer NOT NULL DEFAULT 0;

-- One row: receipts read before reset_at do not count for the reading hint.
CREATE TABLE reading_quality (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    reset_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO reading_quality DEFAULT VALUES;
