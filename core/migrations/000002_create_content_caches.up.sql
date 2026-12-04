-- Copies of Content data, filled from Kafka events. Content stays the source of truth;
-- these may lag behind it by the event delay. No FK to users: these rows mirror
-- Content, and a consumer must not get stuck on a row the database refuses.

-- From user.enrolled. The primary key makes a redelivered event a no-op.
CREATE TABLE enrollments (
    user_id     UUID        NOT NULL,
    course_id   UUID        NOT NULL,
    enrolled_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, course_id)
);

-- From course.published snapshots: the newest snapshot per course (highest version).
CREATE TABLE course_cache (
    course_id  UUID        PRIMARY KEY,
    title      TEXT        NOT NULL,
    version    BIGINT      NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The published lessons of the cached snapshot, replaced with each newer snapshot.
CREATE TABLE course_cache_lessons (
    lesson_id  UUID    PRIMARY KEY,
    course_id  UUID    NOT NULL REFERENCES course_cache (course_id) ON DELETE CASCADE,
    title      TEXT    NOT NULL,
    sort_order INTEGER NOT NULL
);

CREATE INDEX course_cache_lessons_course_idx ON course_cache_lessons (course_id);
