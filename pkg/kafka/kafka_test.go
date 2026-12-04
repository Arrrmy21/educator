package kafka_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"educator/pkg/kafka"
	"educator/pkg/testkafka"
)

func TestParseBrokers(t *testing.T) {
	tests := []struct {
		raw  string
		want []string
	}{
		{"kafka:9092", []string{"kafka:9092"}},
		{" a:1 , b:2 ,, ", []string{"a:1", "b:2"}},
		{"", nil},
	}
	for _, tt := range tests {
		if got := kafka.ParseBrokers(tt.raw); !slices.Equal(got, tt.want) {
			t.Errorf("ParseBrokers(%q) = %v, want %v", tt.raw, got, tt.want)
		}
	}
}

func TestNewClientNeedsBrokers(t *testing.T) {
	if _, err := kafka.NewClient(nil); err == nil {
		t.Error("NewClient(nil) succeeded, want an error")
	}
}

func TestPingFailsWithoutBroker(t *testing.T) {
	cl, err := kafka.NewClient([]string{"127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := cl.Ping(ctx); err == nil {
		t.Error("Ping succeeded without a broker")
	}
}

func TestProduceConsume(t *testing.T) {
	brokers := testkafka.Brokers(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	admin, err := kafka.NewClient(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if err := admin.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	const topic = "test.events"
	for range 2 { // the second call finds the topic and must succeed too
		if err := kafka.EnsureTopics(ctx, admin, topic); err != nil {
			t.Fatalf("EnsureTopics: %v", err)
		}
	}
	// The startup path: the loop creates the topics and returns on its own.
	const startupTopic = "test.startup"
	done := make(chan struct{})
	go func() {
		kafka.EnsureTopicsUntilDone(ctx, admin, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Second, startupTopic)
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("EnsureTopicsUntilDone did not return after creating the topic")
	}

	details, err := kadm.NewClient(admin).ListTopics(ctx, topic, startupTopic)
	// Names, not Has: right after creation a topic can still report "leader not available".
	if err != nil || !slices.Contains(details.Names(), startupTopic) {
		t.Fatalf("topics = %v, err = %v; want %s created", details.Names(), err, startupTopic)
	}
	if err != nil || len(details[topic].Partitions) != kafka.DefaultPartitions {
		t.Fatalf("topic details = %+v, err = %v; want %d partitions", details[topic], err, kafka.DefaultPartitions)
	}

	// Automatic topic creation is off, as in docker-compose.yml: a typo fails loudly.
	producer, err := kafka.NewClient(brokers, kgo.RecordRetries(1), kgo.UnknownTopicRetries(1))
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()
	if err := producer.ProduceSync(ctx, &kgo.Record{Topic: "no.such.topic", Value: []byte("x")}).FirstErr(); err == nil {
		t.Error("producing to a missing topic succeeded")
	}

	want := &kgo.Record{Topic: topic, Key: []byte("course-1"), Value: []byte(`{"hello":"kafka"}`)}
	if err := producer.ProduceSync(ctx, want).FirstErr(); err != nil {
		t.Fatalf("produce: %v", err)
	}

	consumer, err := kafka.NewClient(brokers,
		kgo.ConsumeTopics(topic),
		kgo.ConsumerGroup("test-group"),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	for {
		fetches := consumer.PollFetches(ctx)
		if err := ctx.Err(); err != nil {
			t.Fatal("no record before the deadline")
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			t.Fatalf("fetch: %v", errs[0].Err)
		}
		recs := fetches.Records()
		if len(recs) == 0 {
			continue
		}
		got := recs[0]
		if string(got.Key) != string(want.Key) || string(got.Value) != string(want.Value) {
			t.Errorf("consumed key=%q value=%q, want %q %q", got.Key, got.Value, want.Key, want.Value)
		}
		return
	}
}

func TestEnsureTopicsUntilDoneStopsWithContext(t *testing.T) {
	cl, err := kafka.NewClient([]string{"127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() {
		kafka.EnsureTopicsUntilDone(ctx, cl, slog.New(slog.NewTextHandler(io.Discard, nil)), 100*time.Millisecond, "t")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("EnsureTopicsUntilDone did not return after the context ended")
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("returned before the context ended")
	}
}
