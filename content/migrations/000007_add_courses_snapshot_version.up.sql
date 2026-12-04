-- Counts the course.published snapshots of a course; each one carries the next value,
-- so Core keeps the newest. Bumped under the course row lock, so it follows commit order.
ALTER TABLE courses ADD COLUMN snapshot_version BIGINT NOT NULL DEFAULT 0;
