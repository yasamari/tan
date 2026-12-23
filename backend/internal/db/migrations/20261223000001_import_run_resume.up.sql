-- Add cursor-based pause/resume metadata to import_runs.
ALTER TABLE import_runs
    ADD COLUMN resume_cursor TEXT,
    ADD COLUMN resumed_from_run_id UUID REFERENCES import_runs(id) ON DELETE SET NULL,
    ADD COLUMN cookie_profile TEXT,
    ADD COLUMN max_items INTEGER NOT NULL DEFAULT 0 CHECK (max_items >= 0);

CREATE INDEX import_runs_resumed_from_idx
    ON import_runs (resumed_from_run_id)
    WHERE resumed_from_run_id IS NOT NULL;
