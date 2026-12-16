CREATE INDEX IF NOT EXISTS images_created_at_id_idx ON images (created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS images_size_bytes_id_idx ON images (size_bytes DESC, id DESC);
CREATE INDEX IF NOT EXISTS images_filename_id_idx ON images (original_filename ASC, id ASC);
CREATE INDEX IF NOT EXISTS tags_name_lower_idx ON tags (LOWER(name));
