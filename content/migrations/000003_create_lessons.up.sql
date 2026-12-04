CREATE TABLE lessons (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Courses are only soft-deleted, so this never cascades; lesson queries also
    -- require courses.deleted_at IS NULL, which hides the lessons of a deleted course.
    course_id   UUID        NOT NULL REFERENCES courses (id),
    title       TEXT        NOT NULL CHECK (length(btrim(title)) > 0),
    content     TEXT        NOT NULL DEFAULT '',
    -- Not unique: ties are ordered by created_at, so reordering needs no swaps.
    sort_order  INTEGER     NOT NULL CHECK (sort_order >= 0),
    status      TEXT        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);

-- A course's active lessons in order: the append query and the lesson list (task 010).
CREATE INDEX lessons_course_order_idx ON lessons (course_id, sort_order) WHERE deleted_at IS NULL;
