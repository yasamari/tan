DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vchord') THEN
        CREATE EXTENSION vchord CASCADE;
    END IF;
END
$$;
--bun:split

CREATE TABLE tags (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    category TEXT NOT NULL CHECK (category IN ('general', 'character', 'copyright', 'style', 'artist', 'meta', 'rating')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX tags_category_name_idx ON tags (category, name);

CREATE TABLE image_tags (
    image_id UUID NOT NULL REFERENCES images(id) ON DELETE CASCADE,
    tag_id BIGINT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    source TEXT NOT NULL CHECK (source IN ('auto', 'manual_added', 'manual_removed')),
    confidence REAL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (image_id, tag_id)
);

CREATE INDEX image_tags_active_tag_id_idx ON image_tags (tag_id, image_id) WHERE source <> 'manual_removed';
CREATE INDEX image_tags_image_id_source_idx ON image_tags (image_id, source);

CREATE TABLE image_embeddings (
    image_id UUID PRIMARY KEY REFERENCES images(id) ON DELETE CASCADE,
    model_id TEXT NOT NULL,
    embedding vector(1024) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX image_embeddings_vchord_idx ON image_embeddings USING vchordrq (embedding vector_cosine_ops)
WITH (options = $$
residual_quantization = true
$$);

CREATE TABLE vector_index_state (
    index_name TEXT PRIMARY KEY,
    table_name TEXT NOT NULL,
    lists INTEGER[] NOT NULL DEFAULT '{}',
    probes TEXT NOT NULL DEFAULT '',
    indexed_row_count BIGINT NOT NULL DEFAULT 0,
    last_rebuilt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO vector_index_state (index_name, table_name, lists, probes, indexed_row_count, last_rebuilt_at, updated_at)
VALUES ('image_embeddings_vchord_idx', 'image_embeddings', '{}', '', 0, NOW(), NOW())
ON CONFLICT (index_name) DO NOTHING;
