-- NULL means active; DELETE /courses/{id} sets it (soft delete) and every query skips such rows.
ALTER TABLE courses ADD COLUMN deleted_at TIMESTAMPTZ;
