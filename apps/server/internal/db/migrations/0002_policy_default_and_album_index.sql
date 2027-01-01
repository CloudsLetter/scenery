-- P1-9/P1-15: one default storage policy (partial unique index) and an index
-- for reverse album lookups by image.
UPDATE storage_policies SET is_default = 0
WHERE is_default = 1 AND id NOT IN (
  SELECT id FROM storage_policies WHERE is_default = 1 ORDER BY created_at ASC, id ASC LIMIT 1
);
CREATE UNIQUE INDEX IF NOT EXISTS storage_policies_single_default
  ON storage_policies (is_default) WHERE is_default = 1;
CREATE INDEX IF NOT EXISTS albumimage_image_id ON album_images (image_id);
