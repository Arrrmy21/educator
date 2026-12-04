-- Set from course.deleted. The row stays as a tombstone that carries the deletion's
-- version, so a late course.published cannot bring the course back and a late
-- user.enrolled for it is dropped.
ALTER TABLE course_cache ADD COLUMN deleted_at TIMESTAMPTZ;
