-- Per-lesson progress. A lesson without a row is not started; completed is final.
-- course_id is copied from Core's course cache so progress can be listed per course.
CREATE TABLE user_progress (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    lesson_id    UUID        NOT NULL,
    course_id    UUID        NOT NULL,
    status       TEXT        NOT NULL CHECK (status IN ('started', 'completed')),
    completed_at TIMESTAMPTZ,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT user_progress_user_lesson_key UNIQUE (user_id, lesson_id),
    CONSTRAINT user_progress_completed_at_check CHECK ((status = 'completed') = (completed_at IS NOT NULL))
);

-- GET /users/me/progress pages through a user's enrollments, newest first.
CREATE INDEX enrollments_user_enrolled_idx ON enrollments (user_id, enrolled_at DESC, course_id DESC);

-- Events waiting for the relay (ADR-0005), as in Content.
CREATE TABLE outbox (
    id         BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id   UUID        NOT NULL DEFAULT gen_random_uuid(),
    topic      TEXT        NOT NULL,
    key        TEXT        NOT NULL,
    payload    JSONB       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
