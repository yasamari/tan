DROP TABLE IF EXISTS saved_searches;
DROP INDEX IF EXISTS images_active_favorited_at_id_idx;
ALTER TABLE images DROP COLUMN IF EXISTS favorited_at;
