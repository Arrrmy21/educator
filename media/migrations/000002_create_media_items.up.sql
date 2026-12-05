-- Uploaded files. Videos are 'processing' until transcoded to HLS (task 019), images
-- are 'ready' at once; 'failed' marks a video that could not be transcoded.
CREATE TABLE media_items (
    id           UUID        PRIMARY KEY,
    type         TEXT        NOT NULL CHECK (type IN ('video', 'image')),
    storage_key  TEXT        NOT NULL UNIQUE CHECK (storage_key <> ''),
    content_type TEXT        NOT NULL CHECK (content_type <> ''),
    size_bytes   BIGINT      NOT NULL CHECK (size_bytes > 0),
    status       TEXT        NOT NULL CHECK (status IN ('processing', 'ready', 'failed')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
