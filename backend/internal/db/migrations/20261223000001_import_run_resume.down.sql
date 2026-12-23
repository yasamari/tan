DROP INDEX IF EXISTS import_runs_resumed_from_idx;

ALTER TABLE import_runs
    DROP COLUMN IF EXISTS max_items,
    DROP COLUMN IF EXISTS cookie_profile,
    DROP COLUMN IF EXISTS resumed_from_run_id,
    DROP COLUMN IF EXISTS resume_cursor;
