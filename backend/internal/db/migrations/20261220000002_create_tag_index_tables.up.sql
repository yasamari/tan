DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pgroonga') THEN
        CREATE EXTENSION pgroonga;
    END IF;
END
$$;
--bun:split

CREATE INDEX IF NOT EXISTS tags_name_pgroonga_idx
    ON tags USING pgroonga (name);

CREATE TABLE tag_translations (
    tag_name TEXT NOT NULL,
    lang     TEXT NOT NULL,
    label    TEXT NOT NULL,
    PRIMARY KEY (tag_name, lang)
);

CREATE INDEX tag_translations_label_pgroonga_idx
    ON tag_translations USING pgroonga (label);

CREATE TABLE tag_search_aliases (
    tag_name TEXT NOT NULL PRIMARY KEY,
    terms    TEXT[] NOT NULL DEFAULT '{}'
);

CREATE INDEX tag_search_aliases_terms_pgroonga_idx
    ON tag_search_aliases USING pgroonga (terms);

CREATE TABLE tag_index_sync_state (
    source_url     TEXT PRIMARY KEY,
    etag           TEXT,
    last_modified  TEXT,
    bundle_version INTEGER NOT NULL DEFAULT 0,
    built_date     INTEGER NOT NULL DEFAULT 0,
    tag_count      INTEGER NOT NULL DEFAULT 0,
    synced_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
