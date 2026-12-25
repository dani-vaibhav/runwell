ALTER TABLE chunks
    ADD COLUMN IF NOT EXISTS document_id UUID,
    ADD COLUMN IF NOT EXISTS collection_id UUID;

UPDATE chunks c
SET document_id = v.document_id,
    collection_id = v.collection_id
FROM document_versions v
WHERE c.document_version_id = v.id
  AND (c.document_id IS NULL OR c.collection_id IS NULL);

ALTER TABLE chunks
    ALTER COLUMN document_id SET NOT NULL,
    ALTER COLUMN collection_id SET NOT NULL;

ALTER TABLE chunks
    DROP CONSTRAINT IF EXISTS chunks_document_id_fkey;
ALTER TABLE chunks
    ADD CONSTRAINT chunks_document_id_fkey
    FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE;

ALTER TABLE chunks
    DROP CONSTRAINT IF EXISTS chunks_collection_id_fkey;
ALTER TABLE chunks
    ADD CONSTRAINT chunks_collection_id_fkey
    FOREIGN KEY (collection_id) REFERENCES collections(id) ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS chunks_collection_id_idx ON chunks (collection_id);
CREATE INDEX IF NOT EXISTS chunks_document_id_idx ON chunks (document_id);
