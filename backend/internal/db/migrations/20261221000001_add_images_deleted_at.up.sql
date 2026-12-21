ALTER TABLE images
    ADD COLUMN deleted_at TIMESTAMPTZ NULL;

CREATE INDEX IF NOT EXISTS images_deleted_at_id_idx
    ON images (deleted_at DESC, id DESC)
    WHERE deleted_at IS NOT NULL;
