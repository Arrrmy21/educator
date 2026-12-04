package kafka

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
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

// DeadLetterTopic is the dead-letter topic of a consumer group: records the group
// could not handle are copied there, so one bad record does not stop the others. The
// service that consumes creates it at startup, like the topics it produces.
func DeadLetterTopic(group string) string {
	return group + ".dlt"
}

// Headers of a dead-lettered record, next to the original key and value.
const (
	HeaderSourceTopic     = "dlt.source.topic"
	HeaderSourcePartition = "dlt.source.partition"
	HeaderSourceOffset    = "dlt.source.offset"
	HeaderError           = "dlt.error"
	HeaderAttempts        = "dlt.attempts"
	// HeaderValueDropped is "true" when the value was left out because the copy was
	// too large for the dead-letter topic; the source coordinates still locate it.
	HeaderValueDropped = "dlt.value_dropped"
)

// maxErrorHeader caps the dlt.error header, so the copy stays close to the original's size.
const maxErrorHeader = 1024

// Options configure Consume. Zero values mean the defaults below.
type Options struct {
	// DeadLetterTopic receives records that fail; required (see DeadLetterTopic).
	DeadLetterTopic string
	// MaxAttempts is how often a failing handler runs before its record is
	// dead-lettered. Default 8, which with the default backoff is about a minute.
	MaxAttempts int
	// MinBackoff and MaxBackoff bound the wait between attempts (doubling).
	// Defaults 500ms and 30s.
	MinBackoff, MaxBackoff time.Duration
}

const (
	defaultMaxAttempts = 8
	defaultMinBackoff  = 500 * time.Millisecond
	defaultMaxBackoff  = 30 * time.Second

	commitTimeout = 5 * time.Second
)

// Consume runs handlers for the records cl fetches until ctx ends. Records are handled
// one at a time, in partition order. A failing handler is retried with backoff; after
// opts.MaxAttempts the record goes to the dead-letter topic. A record that cannot be
// handled at all (not a valid envelope, no handler for its topic, or a payload that does
// not decode) goes there at once. Offsets are committed after each handled batch.
//
// Bounding the retries also bounds how long a failing handler blocks group rebalances
// (BlockRebalanceOnPoll). The price: while a dependency such as the database is down,
// records are dead-lettered after about a minute and have to be replayed from the DLT.
func Consume(ctx context.Context, cl *kgo.Client, log *slog.Logger, opts Options, handlers map[string]Handler) {
	if opts.DeadLetterTopic == "" {
		// A programming error: without it every failed record would block forever.
		panic("kafka.Consume: Options.DeadLetterTopic is required")
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = defaultMaxAttempts
	}
	if opts.MinBackoff <= 0 {
		opts.MinBackoff = defaultMinBackoff
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = defaultMaxBackoff
	}
	c := consumer{cl: cl, log: log, opts: opts, handlers: handlers}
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
			if handled && !c.handle(ctx, rec) {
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

type consumer struct {
	cl       *kgo.Client
	log      *slog.Logger
	opts     Options
	handlers map[string]Handler
}

// permanentError marks a failure that retrying cannot fix.
type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// handle handles rec or dead-letters it. It returns false only when ctx ended first.
func (c *consumer) handle(ctx context.Context, rec *kgo.Record) bool {
	attrs := []any{"topic", rec.Topic, "partition", rec.Partition, "offset", rec.Offset}
	handler, ok := c.handlers[rec.Topic]
	if !ok {
		return c.deadLetter(ctx, rec, errors.New("no handler for topic"), 0, attrs)
	}
	env, err := events.Parse(rec.Value)
	if err != nil {
		return c.deadLetter(ctx, rec, err, 0, attrs)
	}
	attrs = append(attrs, "event_id", env.ID)
	backoff := c.opts.MinBackoff
	for attempt := 1; ; attempt++ {
		err := handler(ctx, env)
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		var perm permanentError
		if errors.As(err, &perm) || attempt >= c.opts.MaxAttempts {
			return c.deadLetter(ctx, rec, err, attempt, attrs)
		}
		c.log.WarnContext(ctx, "event handler failed, retrying",
			append(attrs, "attempt", attempt, "error", err, "retry_in", backoff.String())...)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, c.opts.MaxBackoff)
	}
}

// deadLetter copies rec to the dead-letter topic, retrying until Kafka accepts it, so
// the record's offset is committed only once its copy is safe. It returns false only
// when ctx ended first.
func (c *consumer) deadLetter(ctx context.Context, rec *kgo.Record, cause error, attempts int, attrs []any) bool {
	dl := &kgo.Record{
		Topic: c.opts.DeadLetterTopic,
		Key:   rec.Key,
		Value: rec.Value,
		Headers: append(slices.Clone(rec.Headers),
			kgo.RecordHeader{Key: HeaderSourceTopic, Value: []byte(rec.Topic)},
			kgo.RecordHeader{Key: HeaderSourcePartition, Value: []byte(strconv.Itoa(int(rec.Partition)))},
			kgo.RecordHeader{Key: HeaderSourceOffset, Value: []byte(strconv.FormatInt(rec.Offset, 10))},
			kgo.RecordHeader{Key: HeaderError, Value: []byte(truncate(cause.Error(), maxErrorHeader))},
			kgo.RecordHeader{Key: HeaderAttempts, Value: []byte(strconv.Itoa(attempts))},
		),
	}
	backoff := c.opts.MinBackoff
	for {
		err := c.cl.ProduceSync(ctx, dl).FirstErr()
		if err == nil {
			c.log.ErrorContext(ctx, "event dead-lettered",
				append(attrs, "dead_letter_topic", dl.Topic, "attempts", attempts, "error", cause)...)
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if errors.Is(err, kerr.MessageTooLarge) && dl.Value != nil {
			// Retrying cannot help; keep the pointer to the source record instead.
			dl.Value = nil
			dl.Headers = append(dl.Headers, kgo.RecordHeader{Key: HeaderValueDropped, Value: []byte("true")})
			continue
		}
		c.log.WarnContext(ctx, "dead-lettering failed, retrying",
			append(attrs, "dead_letter_topic", dl.Topic, "error", err, "retry_in", backoff.String())...)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, c.opts.MaxBackoff)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// HandlerFor adapts a typed handler: the payload is decoded into T before fn runs. A
// payload that does not decode is dead-lettered without retries.
func HandlerFor[T any](fn func(ctx context.Context, env events.Envelope, data T) error) Handler {
	return func(ctx context.Context, env events.Envelope) error {
		data, err := events.Decode[T](env)
		if err != nil {
			return permanentError{err}
		}
		return fn(ctx, env, data)
	}
}
