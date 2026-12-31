-- Remove unused post grouping mode from saved searches.
ALTER TABLE saved_searches
    DROP COLUMN IF EXISTS group_by;
