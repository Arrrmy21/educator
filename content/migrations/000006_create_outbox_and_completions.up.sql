-- Transactional outbox (docs/adr/0005-transactional-outbox.md): events are written in
-- the transaction of the change and published by the relay, which deletes them.
CREATE TABLE outbox (
    id         BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id   UUID        NOT NULL DEFAULT gen_random_uuid(),
    topic      TEXT        NOT NULL,
    key        TEXT        NOT NULL,
    payload    JSONB       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Lesson completions reported by Core (lesson.completed), for completion stats.
-- The primary key makes a redelivered event a no-op.
CREATE TABLE lesson_completions (
    user_id      UUID        NOT NULL,
    lesson_id    UUID        NOT NULL,
    course_id    UUID        NOT NULL,
    completed_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, lesson_id)
);

-- Stats are per lesson: how many users completed it.
CREATE INDEX lesson_completions_lesson_idx ON lesson_completions (lesson_id);
