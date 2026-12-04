package kafka

import (
	"context"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"educator/pkg/events"
)

// Handler processes one event. It must be idempotent: delivery is at-least-once, so the
// same event can arrive again after a crash or a rebalance.
type Handler func(ctx context.Context, env events.Envelope) error

// NewConsumer returns a client that consumes topics as part of group. Offsets are
// committed by Consume only after the handler succeeded; a new group starts at the
// beginning of each topic, so events produced before the first start are not missed.
func NewConsumer(brokers []string, group string, topics ...string) (*kgo.Client, error) {
	return NewClient(brokers,
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topics...),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		// Partitions are not taken away mid-batch, so a batch is handled and committed
		// by the member that fetched it.
		kgo.BlockRebalanceOnPoll(),
	)
}

const (
	// Retry backoff for a failing handler.
	minBackoff = 500 * time.Millisecond
	maxBackoff = 30 * time.Second

	commitTimeout = 5 * time.Second
)

// Consume runs handlers for the records cl fetches until ctx ends. Records are handled
// one at a time, in partition order. A failing handler is retried with backoff and
// blocks its partition until it succeeds; a record that is not a valid envelope is
// logged and skipped. Offsets are committed after each handled batch.
func Consume(ctx context.Context, cl *kgo.Client, log *slog.Logger, handlers map[string]Handler) {
	for {
		fetches := cl.PollRecords(ctx, 100)
		if ctx.Err() != nil {
			cl.AllowRebalance()
			return
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			log.WarnContext(ctx, "kafka fetch failed", "topic", topic, "partition", partition, "error", err)
		})
		handled := true
		fetches.EachRecord(func(rec *kgo.Record) {
			if handled && !handleWithRetry(ctx, log, handlers, rec) {
				handled = false
			}
		})
		if handled {
			// Not ctx: on shutdown it is already cancelled, and a failed commit would
			// redeliver the whole batch on the next start.
			commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commitTimeout)
			err := cl.CommitUncommittedOffsets(commitCtx)
			cancel()
			if err != nil {
				log.WarnContext(ctx, "kafka commit failed; records may be handled again", "error", err)
			}
		}
		cl.AllowRebalance()
		if !handled {
			return // ctx ended mid-batch; the uncommitted records are fetched again next time
		}
	}
}

// handleWithRetry handles rec, retrying until it succeeds. It returns false only when
// ctx ended first.
func handleWithRetry(ctx context.Context, log *slog.Logger, handlers map[string]Handler, rec *kgo.Record) bool {
	attrs := []any{"topic", rec.Topic, "partition", rec.Partition, "offset", rec.Offset}
	handler, ok := handlers[rec.Topic]
	if !ok {
		log.ErrorContext(ctx, "no handler for topic; skipping record", attrs...)
		return true
	}
	env, err := events.Parse(rec.Value)
	if err != nil {
		log.ErrorContext(ctx, "invalid event; skipping record", append(attrs, "error", err)...)
		return true
	}
	backoff := minBackoff
	for {
		err := handler(ctx, env)
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		log.WarnContext(ctx, "event handler failed, retrying",
			append(attrs, "event_id", env.ID, "error", err, "retry_in", backoff.String())...)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, maxBackoff)
	}
}

// HandlerFor adapts a typed handler: the payload is decoded into T before fn runs. A
// payload that does not decode is an error like any other, so it is retried (and, from
// task 013b, dead-lettered).
func HandlerFor[T any](fn func(ctx context.Context, env events.Envelope, data T) error) Handler {
	return func(ctx context.Context, env events.Envelope) error {
		data, err := events.Decode[T](env)
		if err != nil {
			return err
		}
		return fn(ctx, env, data)
	}
}
