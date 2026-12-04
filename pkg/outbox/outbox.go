// Package outbox implements the transactional outbox (docs/adr/0005-transactional-outbox.md):
// Add stores an event in the same transaction as the change it describes, and Relay
// publishes stored events to Kafka. Each service owns an outbox table with this schema:
//
//	CREATE TABLE outbox (
//	    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
//	    event_id   UUID        NOT NULL DEFAULT gen_random_uuid(),
//	    topic      TEXT        NOT NULL,
//	    key        TEXT        NOT NULL,
//	    payload    JSONB       NOT NULL,
//	    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
//	);
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"educator/pkg/events"
)

// Execer is a pgx.Tx (or pool) the event is written through.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Add stores an event for topic with the given record key. Call it with the transaction
// of the change, so the event exists exactly when the change does.
func Add(ctx context.Context, tx Execer, topic, key string, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("outbox: encode %s: %w", topic, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO outbox (topic, key, payload) VALUES ($1, $2, $3)`, topic, key, payload); err != nil {
		return fmt.Errorf("outbox: insert %s: %w", topic, err)
	}
	return nil
}

// Producer is the part of a Kafka client the relay needs.
type Producer interface {
	ProduceSync(ctx context.Context, rs ...*kgo.Record) kgo.ProduceResults
}

// DefaultProduceTimeout bounds one round's produce call.
const DefaultProduceTimeout = 10 * time.Second

// Relay publishes outbox rows to Kafka, oldest first, and deletes them once Kafka has
// acknowledged them.
type Relay struct {
	// ProduceTimeout bounds how long a round waits for Kafka. franz-go retries a record
	// until it is delivered, so without it a round would keep its transaction (and the
	// row locks) open for the whole of a Kafka outage, and nothing would be logged.
	ProduceTimeout time.Duration

	db       *pgxpool.Pool
	producer Producer
	log      *slog.Logger
	interval time.Duration
	batch    int
}

// NewRelay returns a relay that checks the outbox every interval and publishes up to
// batch rows per round.
func NewRelay(db *pgxpool.Pool, producer Producer, log *slog.Logger, interval time.Duration, batch int) *Relay {
	return &Relay{ProduceTimeout: DefaultProduceTimeout, db: db, producer: producer, log: log, interval: interval, batch: batch}
}

// Run publishes until ctx ends. A full batch is followed by the next round at once,
// so a backlog drains without waiting for the interval.
func (r *Relay) Run(ctx context.Context) {
	for {
		n, err := r.PublishBatch(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			r.log.WarnContext(ctx, "outbox relay failed, retrying", "error", err, "retry_in", r.interval.String())
		}
		if err == nil && n == r.batch {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.interval):
		}
	}
}

// PublishBatch publishes up to one batch of the oldest rows and returns how many it
// published. On error nothing is deleted, so the rows are retried (and may reach Kafka
// twice: delivery is at-least-once).
//
// The rows stay locked until the delete commits; SKIP LOCKED lets another replica's
// relay take the next rows instead of waiting.
func (r *Relay) PublishBatch(ctx context.Context) (int, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("outbox: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, event_id, topic, key, payload, created_at FROM outbox
		ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, r.batch)
	if err != nil {
		return 0, fmt.Errorf("outbox: select: %w", err)
	}
	var (
		ids     []int64
		records []*kgo.Record
	)
	for rows.Next() {
		var id int64
		var env events.Envelope
		var key string
		if err := rows.Scan(&id, &env.ID, &env.Type, &key, &env.Data, &env.OccurredAt); err != nil {
			rows.Close()
			return 0, fmt.Errorf("outbox: scan: %w", err)
		}
		value, err := json.Marshal(env)
		if err != nil {
			rows.Close()
			return 0, fmt.Errorf("outbox: encode envelope %d: %w", id, err)
		}
		ids = append(ids, id)
		records = append(records, &kgo.Record{Topic: env.Type, Key: []byte(key), Value: value})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("outbox: select: %w", err)
	}
	if len(records) == 0 {
		return 0, nil
	}

	produceCtx, cancel := context.WithTimeout(ctx, r.ProduceTimeout)
	err = r.producer.ProduceSync(produceCtx, records...).FirstErr()
	cancel()
	if err != nil {
		return 0, fmt.Errorf("outbox: produce: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM outbox WHERE id = ANY($1)`, ids); err != nil {
		return 0, fmt.Errorf("outbox: delete: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("outbox: commit: %w", err)
	}
	return len(records), nil
}

var _ Execer = pgx.Tx(nil)
