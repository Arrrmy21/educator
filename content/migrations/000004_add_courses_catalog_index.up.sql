-- The student course list (GET /courses): published, active courses, newest first,
-- paged by the (created_at, id) keyset.
CREATE INDEX courses_catalog_idx ON courses (created_at DESC, id DESC)
    WHERE status = 'published' AND deleted_at IS NULL;
