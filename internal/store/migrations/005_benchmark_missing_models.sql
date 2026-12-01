-- Track confirmed catalog misses and the tasks skipped when a model is missing.
ALTER TABLE benchmark_summaries
    ADD COLUMN missing_checks integer NOT NULL DEFAULT 0,
    ADD COLUMN missing integer NOT NULL DEFAULT 0;
