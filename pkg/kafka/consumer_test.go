package kafka_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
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
	dlt := kafka.DeadLetterTopic("test-group")
	producer, err := kafka.NewClient(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()
	if err := kafka.EnsureTopics(ctx, producer, topic, dlt); err != nil {
		t.Fatal(err)
	}
	produce := func(value []byte) {
		t.Helper()
		if err := producer.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte("k"), Value: value}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	produce(envelope(t, "e1", map[string]any{"n": 1}))
	// Three poison records; none of them blocks e2.
	produce([]byte("not an envelope"))
	produce(envelope(t, "p1", map[string]any{"n": 0})) // the handler always fails
	produce(envelope(t, "p2", []int{1, 2}))            // payload does not decode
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
			opts := kafka.Options{DeadLetterTopic: dlt, MaxAttempts: 3, MinBackoff: 10 * time.Millisecond, MaxBackoff: 20 * time.Millisecond}
			kafka.Consume(runCtx, cl, log, opts, map[string]kafka.Handler{topic: kafka.HandlerFor(rec.handle)})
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

	first := &recorder{failures: map[string]int{"e1": 2, "p1": 1000}, done: make(chan struct{}), want: 2}
	run(first)
	if len(first.seen) != 2 || first.seen[0] != "e1" || first.seen[1] != "e2" {
		t.Errorf("seen = %v, want [e1 e2]: e1 retried until it succeeded, in order", first.seen)
	}
	if left := first.failures["p1"]; left != 1000-3 {
		t.Errorf("p1 ran %d times, want MaxAttempts (3)", 1000-left)
	}

	// The poison records are in the dead-letter topic, in order, with their origin.
	reader, err := kafka.NewClient(brokers, kgo.ConsumeTopics(dlt), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var dead []*kgo.Record
	for len(dead) < 3 && ctx.Err() == nil {
		reader.PollFetches(ctx).EachRecord(func(r *kgo.Record) { dead = append(dead, r) })
	}
	wantAttempts := []string{"0", "3", "1"}
	for i, r := range dead {
		h := map[string]string{}
		for _, kv := range r.Headers {
			h[kv.Key] = string(kv.Value)
		}
		if string(r.Key) != "k" || h[kafka.HeaderSourceTopic] != topic || h[kafka.HeaderSourceOffset] != strconv.Itoa(i+1) ||
			h[kafka.HeaderAttempts] != wantAttempts[i] || h[kafka.HeaderError] == "" {
			t.Errorf("dead letter %d: key %q, headers %v; want source offset %d, attempts %s", i, r.Key, h, i+1, wantAttempts[i])
		}
	}
	if len(dead) != 3 {
		t.Fatalf("dead letters = %d, want 3", len(dead))
	}

	// Offsets were committed: a restarted member of the group gets only new events.
	produce(envelope(t, "e3", map[string]any{"n": 3}))
	second := &recorder{done: make(chan struct{}), want: 1}
	run(second)
	if len(second.seen) != 1 || second.seen[0] != "e3" {
		t.Errorf("after restart seen = %v, want [e3]", second.seen)
	}
}

func TestConsumeRequiresDeadLetterTopic(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Consume without a dead-letter topic did not panic")
		}
	}()
	kafka.Consume(context.Background(), nil, slog.New(slog.NewTextHandler(io.Discard, nil)), kafka.Options{}, nil)
}

// A record whose dead-letter copy is too large for the DLT is dead-lettered without
// its value instead of blocking its partition. It also has no handler, which sends it
// to the DLT at once.
func TestConsumeDropsValueTooLargeForDeadLetterTopic(t *testing.T) {
	brokers := testkafka.Brokers(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const topic, dlt = "big.test", "big-group.dlt"
	cl, err := kafka.NewClient(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if err := kafka.EnsureTopics(ctx, cl, topic); err != nil {
		t.Fatal(err)
	}
	small := "4096"
	if _, err := kadm.NewClient(cl).CreateTopic(ctx, 1, -1, map[string]*string{"max.message.bytes": &small}, dlt); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 8000) // random, so compression cannot shrink it below the DLT limit
	_, _ = rand.Read(big)
	if err := cl.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte("k"), Value: big}).FirstErr(); err != nil {
		t.Fatal(err)
	}

	consumer, err := kafka.NewConsumer(brokers, "big-group", topic)
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		opts := kafka.Options{DeadLetterTopic: dlt, MinBackoff: 10 * time.Millisecond, MaxBackoff: 20 * time.Millisecond}
		kafka.Consume(runCtx, consumer, slog.New(slog.NewTextHandler(io.Discard, nil)), opts, map[string]kafka.Handler{})
		close(finished)
	}()
	defer func() { stop(); <-finished; consumer.Close() }()

	reader, err := kafka.NewClient(brokers, kgo.ConsumeTopics(dlt), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var dead *kgo.Record
	for dead == nil && ctx.Err() == nil {
		reader.PollFetches(ctx).EachRecord(func(r *kgo.Record) { dead = r })
	}
	if dead == nil {
		t.Fatal("nothing dead-lettered")
	}
	h := map[string]string{}
	for _, kv := range dead.Headers {
		h[kv.Key] = string(kv.Value)
	}
	if len(dead.Value) != 0 || h[kafka.HeaderValueDropped] != "true" || h[kafka.HeaderSourceTopic] != topic || h[kafka.HeaderSourceOffset] != "0" {
		t.Errorf("dead letter: %d value bytes, headers %v", len(dead.Value), h)
	}
}
