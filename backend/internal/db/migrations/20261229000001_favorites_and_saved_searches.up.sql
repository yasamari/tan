-- Add favorite timestamp to images for quick favoriting, filtering, and chronological favorite sorting.
ALTER TABLE images
    ADD COLUMN favorited_at TIMESTAMPTZ NULL;

CREATE INDEX images_active_favorited_at_id_idx
    ON images (favorited_at DESC, id DESC)
    WHERE deleted_at IS NULL AND favorited_at IS NOT NULL;

-- Saved library search presets with explicit user ordering.
CREATE TABLE saved_searches (
    id             UUID PRIMARY KEY,
    name           TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
    tags           TEXT[] NOT NULL DEFAULT '{}',
    exclude_tags   TEXT[] NOT NULL DEFAULT '{}',
    query          TEXT NOT NULL DEFAULT '',
    tagged         TEXT NOT NULL DEFAULT 'all' CHECK (tagged IN ('all', 'tagged', 'untagged')),
    favorites_only BOOLEAN NOT NULL DEFAULT FALSE,
    group_by       TEXT NOT NULL DEFAULT 'none' CHECK (group_by IN ('none', 'post')),
    sort           TEXT NOT NULL DEFAULT 'newest' CHECK (sort IN ('newest', 'oldest', 'posted_newest', 'posted_oldest', 'favorited_newest', 'largest', 'filename', 'shuffle')),
    position       INTEGER NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX saved_searches_position_created_idx
    ON saved_searches (position ASC, created_at DESC, id ASC);
