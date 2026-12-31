-- Restore post grouping column on saved searches.
ALTER TABLE saved_searches
    ADD COLUMN IF NOT EXISTS group_by TEXT NOT NULL DEFAULT 'none' CHECK (group_by IN ('none', 'post'));
