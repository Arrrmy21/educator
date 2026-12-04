package outbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/outbox"
	"educator/pkg/testdb"
	"educator/pkg/testkafka"
)

// schema is the outbox table each service creates in its own migrations.
const schema = `CREATE TABLE outbox (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id   UUID        NOT NULL DEFAULT gen_random_uuid(),
    topic      TEXT        NOT NULL,
    key        TEXT        NOT NULL,
    payload    JSONB       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`

func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.Pool(t, testdb.DSN(t))
	if _, err := db.Exec(context.Background(), schema); err != nil {
		t.Fatal(err)
	}
	return db
}

func pending(t *testing.T, db *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM outbox`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type payload struct {
	N int `json:"n"`
}

// failingProducer fails every produce, as when Kafka is down.
type failingProducer struct{}

func (failingProducer) ProduceSync(_ context.Context, rs ...*kgo.Record) kgo.ProduceResults {
	res := make(kgo.ProduceResults, 0, len(rs))
	for _, r := range rs {
		res = append(res, kgo.ProduceResult{Record: r, Err: errors.New("broker unreachable")})
	}
	return res
}

// hangingProducer blocks until its context ends, as franz-go does while no broker is
// reachable (it retries a record forever by default).
type hangingProducer struct{}

func (hangingProducer) ProduceSync(ctx context.Context, rs ...*kgo.Record) kgo.ProduceResults {
	<-ctx.Done()
	return kgo.ProduceResults{{Record: rs[0], Err: ctx.Err()}}
}

func TestRelayGivesUpOnAHangingProduce(t *testing.T) {
	db := newDB(t)
	ctx := context.Background()
	if err := outbox.Add(ctx, db, "t", "k", payload{N: 1}); err != nil {
		t.Fatal(err)
	}
	relay := outbox.NewRelay(db, hangingProducer{}, discard(), time.Second, 10)
	relay.ProduceTimeout = 200 * time.Millisecond
	start := time.Now()
	if _, err := relay.PublishBatch(ctx); err == nil {
		t.Fatal("PublishBatch succeeded with a hanging producer")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("PublishBatch took %v; it must not hold its transaction open while Kafka is down", took)
	}
	if n := pending(t, db); n != 1 {
		t.Errorf("%d rows left, want 1", n)
	}
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestAddFollowsTheTransaction(t *testing.T) {
	db := newDB(t)
	ctx := context.Background()

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := outbox.Add(ctx, tx, "t", "k", payload{N: 1}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := pending(t, db); n != 0 {
		t.Fatalf("after rollback: %d rows, want 0", n)
	}

	tx, err = db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := outbox.Add(ctx, tx, "t", "k", payload{N: 2}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := pending(t, db); n != 1 {
		t.Fatalf("after commit: %d rows, want 1", n)
	}
}

func TestRelayKeepsRowsWhileKafkaIsDown(t *testing.T) {
	db := newDB(t)
	ctx := context.Background()
	if err := outbox.Add(ctx, db, "t", "k", payload{N: 1}); err != nil {
		t.Fatal(err)
	}
	relay := outbox.NewRelay(db, failingProducer{}, discard(), time.Second, 10)
	if _, err := relay.PublishBatch(ctx); err == nil {
		t.Fatal("PublishBatch succeeded with a failing producer")
	}
	if n := pending(t, db); n != 1 {
		t.Errorf("%d rows left, want 1 (kept for the next attempt)", n)
	}
}

func TestRelayPublishesInOrder(t *testing.T) {
	db := newDB(t)
	brokers := testkafka.Brokers(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	cl, err := kafka.NewClient(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	const topic = "outbox.test"
	if err := kafka.EnsureTopics(ctx, cl, topic); err != nil {
		t.Fatal(err)
	}

	const total = 5
	for i := range total {
		if err := outbox.Add(ctx, db, topic, "same-key", payload{N: i}); err != nil {
			t.Fatal(err)
		}
	}

	relay := outbox.NewRelay(db, cl, discard(), 50*time.Millisecond, 2) // several rounds
	relayCtx, stopRelay := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { relay.Run(relayCtx); close(done) }()

	consumer, err := kafka.NewClient(brokers, kgo.ConsumeTopics(topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()

	var got []events.Envelope
	for len(got) < total {
		fetches := consumer.PollFetches(ctx)
		if ctx.Err() != nil {
			t.Fatalf("got %d of %d events before the deadline", len(got), total)
		}
		fetches.EachRecord(func(r *kgo.Record) {
			if string(r.Key) != "same-key" {
				t.Errorf("key = %q", r.Key)
			}
			env, err := events.Parse(r.Value)
			if err != nil {
				t.Fatalf("record %s: %v", r.Value, err)
			}
			got = append(got, env)
		})
	}
	stopRelay()
	<-done

	for i, env := range got {
		data, err := events.Decode[payload](env)
		if err != nil || data.N != i {
			t.Errorf("event %d: data = %+v, err = %v; want n=%d (publish order)", i, data, err, i)
		}
		if env.Type != topic || env.ID == "" || env.OccurredAt.IsZero() {
			t.Errorf("event %d: envelope = %+v", i, env)
		}
	}
	if n := pending(t, db); n != 0 {
		t.Errorf("%d rows left after publishing, want 0", n)
	}
	raw, _ := json.Marshal(got[0])
	if _, err := events.Parse(raw); err != nil {
		t.Errorf("envelope does not round-trip: %v", err)
	}
}
