-- Lessons Core learned are deleted (lesson.deleted). A course.published snapshot taken
-- before the deletion can arrive after it; its copy of the lesson is skipped.
CREATE TABLE course_cache_deleted_lessons (
    lesson_id  UUID        PRIMARY KEY,
    course_id  UUID        NOT NULL,
    deleted_at TIMESTAMPTZ NOT NULL
);
