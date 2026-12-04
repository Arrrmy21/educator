package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/testkafka"
)

func envelope(t *testing.T, id string, data any) []byte {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	v, err := json.Marshal(events.Envelope{ID: id, Type: "consumer.test", OccurredAt: time.Now(), Data: raw})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type recorder struct {
	mu       sync.Mutex
	seen     []string
	failures map[string]int // event ID -> times to fail before succeeding
	done     chan struct{}
	want     int
}

func (r *recorder) handle(_ context.Context, env events.Envelope, _ map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failures[env.ID] > 0 {
		r.failures[env.ID]--
		return errors.New("transient failure")
	}
	r.seen = append(r.seen, env.ID)
	if len(r.seen) == r.want {
		close(r.done)
	}
	return nil
}

func TestConsume(t *testing.T) {
	brokers := testkafka.Brokers(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	const topic = "consumer.test"
	producer, err := kafka.NewClient(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()
	if err := kafka.EnsureTopics(ctx, producer, topic); err != nil {
		t.Fatal(err)
	}
	produce := func(value []byte) {
		t.Helper()
		if err := producer.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte("k"), Value: value}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	produce(envelope(t, "e1", map[string]any{"n": 1}))
	produce([]byte("not an envelope")) // skipped, does not block e2
	produce(envelope(t, "e2", map[string]any{"n": 2}))

	run := func(rec *recorder) {
		t.Helper()
		cl, err := kafka.NewConsumer(brokers, "test-group", topic)
		if err != nil {
			t.Fatal(err)
		}
		runCtx, stop := context.WithCancel(ctx)
		finished := make(chan struct{})
		go func() {
			kafka.Consume(runCtx, cl, log, map[string]kafka.Handler{topic: kafka.HandlerFor(rec.handle)})
			close(finished)
		}()
		select {
		case <-rec.done:
		case <-ctx.Done():
			t.Fatalf("saw %v before the deadline", rec.seen)
		}
		stop()
		<-finished
		cl.Close()
	}

	first := &recorder{failures: map[string]int{"e1": 2}, done: make(chan struct{}), want: 2}
	run(first)
	if len(first.seen) != 2 || first.seen[0] != "e1" || first.seen[1] != "e2" {
		t.Errorf("seen = %v, want [e1 e2]: e1 retried until it succeeded, in order", first.seen)
	}

	// Offsets were committed: a restarted member of the group gets only new events.
	produce(envelope(t, "e3", map[string]any{"n": 3}))
	second := &recorder{done: make(chan struct{}), want: 1}
	run(second)
	if len(second.seen) != 1 || second.seen[0] != "e3" {
		t.Errorf("after restart seen = %v, want [e3]", second.seen)
	}
}
