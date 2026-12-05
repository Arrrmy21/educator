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
