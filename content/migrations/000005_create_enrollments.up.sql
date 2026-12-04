CREATE TABLE enrollments (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- A Core user ID. No FK: users live in core_db, which this service never reads.
    user_id     UUID        NOT NULL,
    course_id   UUID        NOT NULL REFERENCES courses (id),
    enrolled_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Also the lookup index for the gateway's enrollment check (user_id, course_id).
    CONSTRAINT enrollments_user_course_key UNIQUE (user_id, course_id)
);
