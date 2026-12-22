DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vchord') THEN
        CREATE EXTENSION vchord CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pgroonga') THEN
        CREATE EXTENSION pgroonga;
    END IF;
END
$$;
--bun:split

-- Canonical tags (enforced lowercase so joins/lookups never need LOWER()).
CREATE TABLE tags (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE CHECK (name = LOWER(name)),
    category   TEXT NOT NULL CHECK (category IN ('general', 'character', 'copyright', 'style', 'artist', 'meta', 'rating')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX tags_category_name_idx ON tags (category, name);
CREATE INDEX tags_name_pgroonga_idx ON tags USING pgroonga (name);

-- Tag search index (danbooru-tag-index translations & aliases).
CREATE TABLE tag_translations (
    tag_name TEXT NOT NULL CHECK (tag_name = LOWER(tag_name)),
    lang     TEXT NOT NULL,
    label    TEXT NOT NULL,
    PRIMARY KEY (tag_name, lang)
);

CREATE INDEX tag_translations_label_pgroonga_idx ON tag_translations USING pgroonga (label);

CREATE TABLE tag_search_aliases (
    tag_name TEXT NOT NULL PRIMARY KEY CHECK (tag_name = LOWER(tag_name)),
    terms    TEXT[] NOT NULL DEFAULT '{}'
);

CREATE INDEX tag_search_aliases_terms_pgroonga_idx ON tag_search_aliases USING pgroonga (terms);

CREATE TABLE tag_index_sync_state (
    source_url     TEXT PRIMARY KEY,
    etag           TEXT,
    last_modified  TEXT,
    bundle_version INTEGER NOT NULL DEFAULT 0,
    built_date     INTEGER NOT NULL DEFAULT 0,
    tag_count      INTEGER NOT NULL DEFAULT 0,
    synced_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Normalized external authors linked to a canonical artist tag.
CREATE TABLE authors (
    id          UUID PRIMARY KEY,
    site        TEXT NOT NULL CHECK (site = LOWER(site)),
    external_id TEXT NOT NULL,
    name        TEXT,
    handle      TEXT,
    url         TEXT,
    tag_id      BIGINT REFERENCES tags(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT authors_site_external_id_uidx UNIQUE (site, external_id)
);

CREATE INDEX authors_tag_id_idx ON authors (tag_id) WHERE tag_id IS NOT NULL;
CREATE INDEX authors_name_pgroonga_idx ON authors USING pgroonga (name);
CREATE INDEX authors_handle_pgroonga_idx ON authors USING pgroonga (handle);

-- External source posts (retains raw_metadata JSONB for future parser re-analysis).
CREATE TABLE posts (
    id           UUID PRIMARY KEY,
    site         TEXT NOT NULL CHECK (site = LOWER(site)),
    external_id  TEXT NOT NULL,
    source_url   TEXT NOT NULL,
    title        TEXT,
    caption      TEXT,
    author_id    UUID REFERENCES authors(id) ON DELETE SET NULL,
    posted_at    TIMESTAMPTZ,
    raw_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT posts_site_external_id_uidx UNIQUE (site, external_id)
);

CREATE INDEX posts_author_id_idx ON posts (author_id) WHERE author_id IS NOT NULL;
CREATE INDEX posts_posted_at_idx ON posts (posted_at DESC NULLS LAST);
CREATE INDEX posts_title_pgroonga_idx ON posts USING pgroonga (title);
CREATE INDEX posts_caption_pgroonga_idx ON posts USING pgroonga (caption);

-- Periodic URL import subscriptions and execution history.
CREATE TABLE import_sources (
    id                UUID PRIMARY KEY,
    name              TEXT NOT NULL,
    site              TEXT NOT NULL CHECK (site = LOWER(site)),
    url               TEXT NOT NULL,
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    interval_minutes  INTEGER NOT NULL DEFAULT 60 CHECK (interval_minutes >= 5),
    abort_after_skips INTEGER NOT NULL DEFAULT 5 CHECK (abort_after_skips >= 0),
    max_items_per_run INTEGER NOT NULL DEFAULT 0 CHECK (max_items_per_run >= 0),
    sleep_min_sec     REAL,
    sleep_max_sec     REAL,
    sleep_request_min REAL,
    sleep_request_max REAL,
    cookie_profile    TEXT,
    enable_real_cls   BOOLEAN,
    extra_options     JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_run_at       TIMESTAMPTZ,
    last_status       TEXT,
    last_error        TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE import_runs (
    id               UUID PRIMARY KEY,
    source_id        UUID REFERENCES import_sources(id) ON DELETE SET NULL,
    trigger          TEXT NOT NULL CHECK (trigger IN ('manual_url', 'periodic', 'manual_source')),
    target_url       TEXT NOT NULL,
    site_hint        TEXT,
    enable_real_cls  BOOLEAN,
    status           TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'partial', 'failed', 'cancelled')),
    river_job_id     BIGINT,
    discovered_count INTEGER NOT NULL DEFAULT 0,
    imported_count   INTEGER NOT NULL DEFAULT 0,
    skipped_count    INTEGER NOT NULL DEFAULT 0,
    failed_count     INTEGER NOT NULL DEFAULT 0,
    aborted_early    BOOLEAN NOT NULL DEFAULT FALSE,
    error_message    TEXT,
    started_at       TIMESTAMPTZ,
    finished_at      TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX import_runs_source_created_idx ON import_runs (source_id, created_at DESC);
CREATE INDEX import_runs_created_at_idx ON import_runs (created_at DESC);
CREATE INDEX import_runs_status_created_idx ON import_runs (status, created_at DESC);

-- Guarantee at most one active (queued/running) import run per periodic source across all triggers.
CREATE UNIQUE INDEX import_runs_active_source_uidx
    ON import_runs (source_id)
    WHERE source_id IS NOT NULL AND status IN ('queued', 'running');

-- Encrypted site credentials (Netscape cookies and/or extractor options) managed via WebUI.
CREATE TABLE import_credentials (
    id                UUID PRIMARY KEY,
    name              TEXT NOT NULL UNIQUE,
    site              TEXT NOT NULL CHECK (site = LOWER(site)),
    has_cookie        BOOLEAN NOT NULL DEFAULT FALSE,
    option_keys       TEXT[] NOT NULL DEFAULT '{}',
    encrypted_payload BYTEA NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX import_credentials_site_idx ON import_credentials (site);

-- PostgreSQL download archive read by gallery-dl and committed transactionally by tan.
CREATE TABLE gallery_dl_archive (
    entry TEXT PRIMARY KEY
);

-- Content-addressed original images (unique by SHA-256).
CREATE TABLE images (
    id                  UUID PRIMARY KEY,
    original_filename   TEXT NOT NULL,
    storage_path        TEXT NOT NULL UNIQUE,
    mime_type           TEXT NOT NULL,
    size_bytes          BIGINT NOT NULL,
    sha256              TEXT NOT NULL UNIQUE,
    width               INTEGER,
    height              INTEGER,
    thumbhash           TEXT,
    import_run_id       UUID REFERENCES import_runs(id) ON DELETE SET NULL,
    import_source_id    UUID REFERENCES import_sources(id) ON DELETE SET NULL,
    enable_real_cls     BOOLEAN,
    posted_at           TIMESTAMPTZ NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at          TIMESTAMPTZ NULL,
    deleted_reason      TEXT CHECK (deleted_reason IN ('manual', 'validation_real', 'validation_not_painting')),
    validation_override BOOLEAN NOT NULL DEFAULT FALSE,
    CONSTRAINT images_deleted_reason_requires_deleted_at CHECK (deleted_at IS NOT NULL OR deleted_reason IS NULL)
);

CREATE INDEX images_active_created_at_id_idx
    ON images (created_at DESC, id DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX images_active_posted_at_id_idx
    ON images (COALESCE(posted_at, created_at) DESC, id DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX images_active_size_bytes_id_idx
    ON images (size_bytes DESC, id DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX images_active_filename_id_idx
    ON images (original_filename ASC, id ASC)
    WHERE deleted_at IS NULL;

CREATE INDEX images_deleted_at_id_idx
    ON images (deleted_at DESC, id DESC)
    WHERE deleted_at IS NOT NULL;

CREATE INDEX images_deleted_reason_idx
    ON images (deleted_reason, deleted_at DESC, id DESC)
    WHERE deleted_at IS NOT NULL;

CREATE INDEX images_import_run_id_idx
    ON images (import_run_id)
    WHERE import_run_id IS NOT NULL;

CREATE INDEX images_import_source_id_idx
    ON images (import_source_id)
    WHERE import_source_id IS NOT NULL;

-- Many-to-many link between content-addressed images and external posts (supports multi-source artworks).
CREATE TABLE image_posts (
    image_id         UUID NOT NULL REFERENCES images(id) ON DELETE CASCADE,
    post_id          UUID NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    page_index       INTEGER NOT NULL DEFAULT 0 CHECK (page_index >= 0),
    source_media_url TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (image_id, post_id),
    CONSTRAINT image_posts_post_page_uidx UNIQUE (post_id, page_index)
);

CREATE INDEX image_posts_post_id_page_idx
    ON image_posts (post_id, page_index ASC, image_id ASC);

CREATE INDEX image_posts_image_id_created_idx
    ON image_posts (image_id, created_at ASC, post_id ASC);

-- Generated derivative variants (thumbnail / preview).
CREATE TABLE image_variants (
    id           UUID PRIMARY KEY,
    image_id     UUID NOT NULL REFERENCES images(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('thumbnail', 'preview')),
    spec_version SMALLINT NOT NULL DEFAULT 1,
    storage_path TEXT NOT NULL UNIQUE,
    mime_type    TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL,
    width        INTEGER NOT NULL,
    height       INTEGER NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT image_variants_image_id_kind_uidx UNIQUE (image_id, kind)
);

CREATE INDEX image_variants_image_id_idx ON image_variants (image_id);

-- Active per-image tag assignments (suppressions live in image_tag_suppressions).
CREATE TABLE image_tags (
    image_id   UUID NOT NULL REFERENCES images(id) ON DELETE CASCADE,
    tag_id     BIGINT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    source     TEXT NOT NULL CHECK (source IN ('auto', 'classifier', 'metadata', 'manual_added')),
    confidence REAL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (image_id, tag_id)
);

CREATE INDEX image_tags_tag_id_image_id_idx ON image_tags (tag_id, image_id);
CREATE INDEX image_tags_image_id_source_idx ON image_tags (image_id, source);

-- Explicit manual tag removal tombstones so automated tagging/classification never re-adds removed tags.
CREATE TABLE image_tag_suppressions (
    image_id   UUID NOT NULL REFERENCES images(id) ON DELETE CASCADE,
    tag_id     BIGINT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (image_id, tag_id)
);

-- Pre-stage validation and anime classification results.
CREATE TABLE image_validations (
    image_id          UUID PRIMARY KEY REFERENCES images(id) ON DELETE CASCADE,
    real_cls_model_id TEXT,
    real_cls_label    TEXT,
    real_cls_score    REAL,
    cls_model_id      TEXT,
    cls_label         TEXT,
    cls_score         REAL,
    cls_scores        JSONB NOT NULL DEFAULT '{}'::jsonb,
    decision          TEXT NOT NULL CHECK (decision IN ('passed', 'rejected_real', 'rejected_not_painting')),
    evaluated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Dense feature embeddings for visual similarity search.
CREATE TABLE image_embeddings (
    image_id   UUID PRIMARY KEY REFERENCES images(id) ON DELETE CASCADE,
    model_id   TEXT NOT NULL,
    embedding  vector(1024) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX image_embeddings_vchord_idx ON image_embeddings USING vchordrq (embedding vector_cosine_ops)
WITH (options = $$
residual_quantization = true
$$);

CREATE TABLE vector_index_state (
    index_name        TEXT PRIMARY KEY,
    table_name        TEXT NOT NULL,
    lists             INTEGER[] NOT NULL DEFAULT '{}',
    probes            TEXT NOT NULL DEFAULT '',
    indexed_row_count BIGINT NOT NULL DEFAULT 0,
    last_rebuilt_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO vector_index_state (index_name, table_name, lists, probes, indexed_row_count, last_rebuilt_at, updated_at)
VALUES ('image_embeddings_vchord_idx', 'image_embeddings', '{}', '', 0, NOW(), NOW())
ON CONFLICT (index_name) DO NOTHING;

-- Globally shared JSON settings documents.
CREATE TABLE app_settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Transactional outbox for reliable blob deletion after permanent image removal.
CREATE TABLE deleted_blobs (
    storage_path TEXT PRIMARY KEY,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
