-- One benchmark groups a run and its reruns (and the arms of a sweep).
-- benchmark_id is stable when a parent run is deleted, unlike parent_run_id
-- which is set to NULL on delete. It is the topmost ancestor's comparison_id
-- when set, otherwise the topmost ancestor's own id.
ALTER TABLE benchmark_runs ADD COLUMN benchmark_id uuid;

WITH RECURSIVE ancestors (id, ancestor_id, depth, visited) AS (
    SELECT id, id, 0, ARRAY[id] FROM benchmark_runs
    UNION ALL
    SELECT a.id, r.parent_run_id, a.depth + 1, a.visited || r.parent_run_id
    FROM ancestors a
    JOIN benchmark_runs r ON r.id = a.ancestor_id
    WHERE r.parent_run_id IS NOT NULL AND NOT (r.parent_run_id = ANY (a.visited))
),
topmost AS (
    SELECT DISTINCT ON (id) id, ancestor_id
    FROM ancestors
    ORDER BY id, depth DESC
)
UPDATE benchmark_runs br
SET benchmark_id = COALESCE(anc.comparison_id, anc.id)
FROM topmost t
JOIN benchmark_runs anc ON anc.id = t.ancestor_id
WHERE br.id = t.id;

-- The default keeps an older release able to create runs after a rollback.
ALTER TABLE benchmark_runs ALTER COLUMN benchmark_id SET DEFAULT gen_random_uuid(),
    ALTER COLUMN benchmark_id SET NOT NULL;

CREATE INDEX benchmark_runs_benchmark_id_idx ON benchmark_runs (benchmark_id);
