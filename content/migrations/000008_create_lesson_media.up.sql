-- Media items shown by a lesson (ADR-0006). media_id is a Media Service ID: no FK, the
-- items live in media_db. Rows of a deleted lesson stay; every query joins active lessons.
CREATE TABLE lesson_media (
    lesson_id  UUID        NOT NULL REFERENCES lessons (id),
    media_id   UUID        NOT NULL,
    -- Not unique, like lessons.sort_order: ties are ordered by media_id.
    sort_order INTEGER     NOT NULL CHECK (sort_order >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (lesson_id, media_id)
);

-- The gateway's media access checks look a media item up by its ID.
CREATE INDEX lesson_media_media_idx ON lesson_media (media_id);

-- Final type and status of media items, from Media's media.processed events. An item
-- without a row has not finished processing yet.
CREATE TABLE media_cache (
    media_id   UUID        PRIMARY KEY,
    type       TEXT        NOT NULL CHECK (type IN ('video', 'image')),
    status     TEXT        NOT NULL CHECK (status IN ('ready', 'failed')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
