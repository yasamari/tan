DROP INDEX IF EXISTS images_deleted_at_id_idx;

ALTER TABLE images
    DROP COLUMN IF EXISTS deleted_at;
