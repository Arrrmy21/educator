// Package kafka holds the Kafka client setup shared by all services: the event topic
// names, a client constructor, and topic creation. The broker has automatic topic
// creation off, so each service creates the topics it produces at startup.
package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Event topics (docs/architecture.md, "Asynchronous (Kafka)").
const (
	TopicUserEnrolled    = "user.enrolled"
	TopicCoursePublished = "course.published"
	TopicLessonCompleted = "lesson.completed"
	TopicLessonDeleted   = "lesson.deleted"
	TopicCourseDeleted   = "course.deleted"
	TopicMediaUploaded   = "media.uploaded"
	TopicMediaProcessed  = "media.processed"
)

// DefaultPartitions is the partition count for new topics: enough for a few consumers
// per group, and events of one entity always share a partition through the record key.
const DefaultPartitions = 3

// ParseBrokers splits a comma-separated broker list ("kafka:9092,kafka2:9092"),
// dropping blanks.
func ParseBrokers(raw string) []string {
	var brokers []string
	for _, b := range strings.Split(raw, ",") {
		if b = strings.TrimSpace(b); b != "" {
			brokers = append(brokers, b)
		}
	}
	return brokers
}

// NewClient returns a client for brokers. It connects lazily, so it can be created
// while Kafka is down; Ping reports whether a broker is reachable, which makes the
// client usable as a health.Checker.
func NewClient(brokers []string, opts ...kgo.Opt) (*kgo.Client, error) {
	if len(brokers) == 0 {
		return nil, errors.New("kafka: no brokers")
	}
	// A short dial timeout keeps readiness checks and producers from hanging on a
	// stopped broker (the default is 10s).
	base := []kgo.Opt{kgo.SeedBrokers(brokers...), kgo.DialTimeout(2 * time.Second)}
	cl, err := kgo.NewClient(append(base, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("kafka: new client: %w", err)
	}
	return cl, nil
}

// EnsureTopics creates the topics that do not exist yet, with DefaultPartitions and the
// broker's default replication factor. Existing topics are left as they are.
func EnsureTopics(ctx context.Context, cl *kgo.Client, topics ...string) error {
	// kadm.Client.Close would close cl, which the caller owns, so it is never called.
	resps, err := kadm.NewClient(cl).CreateTopics(ctx, DefaultPartitions, -1, nil, topics...)
	if err != nil {
		return fmt.Errorf("kafka: create topics: %w", err)
	}
	for _, r := range resps.Sorted() {
		if r.Err != nil && !errors.Is(r.Err, kerr.TopicAlreadyExists) {
			return fmt.Errorf("kafka: create topic %s: %w", r.Topic, r.Err)
		}
	}
	return nil
}

// EnsureTopicsUntilDone runs EnsureTopics every interval until it succeeds or ctx ends,
// so a service can start, and serve its synchronous API, before Kafka is up.
func EnsureTopicsUntilDone(ctx context.Context, cl *kgo.Client, log *slog.Logger, interval time.Duration, topics ...string) {
	for {
		attemptCtx, cancel := context.WithTimeout(ctx, interval)
		err := EnsureTopics(attemptCtx, cl, topics...)
		cancel()
		if err == nil {
			log.InfoContext(ctx, "kafka topics ready", "topics", topics)
			return
		}
		if ctx.Err() != nil {
			return
		}
		log.WarnContext(ctx, "kafka topics not created yet, retrying", "error", err, "retry_in", interval.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
