# ADR-0005: Events via Transactional Outbox and Snapshot Events

**Status**: Accepted
**Date**: 2026-12-04

## Context

Services exchange domain events over Kafka (architecture.md, "Asynchronous (Kafka)"). The failure-mode table promises that when Kafka is down, sync paths keep working and "events [are] replayed when Kafka recovers". Publishing straight after a database commit cannot keep that promise: an event is lost when Kafka is down or the process dies between the commit and the publish.

Core also needs data it does not own: which users are enrolled where, and which lessons a course has (to accept progress only for lessons of courses the user is enrolled in, and to compute completion on read).

## Decision

### Transactional outbox

- Each producing service has an `outbox` table in its own database. A change and its event are written in the same transaction (`pkg/outbox.Add`).
- A relay goroutine in the same service (`pkg/outbox.Relay`) reads the oldest rows (`FOR UPDATE SKIP LOCKED`), produces them to Kafka, and deletes them in the same transaction. A round gives up after a produce timeout, so while Kafka is down the transaction is rolled back, the failure is logged, and the rows wait; nothing is lost.
- Delivery is at-least-once: a crash between produce and commit publishes a row again. Consumers must be idempotent (AGENTS.md).

### Envelope

Every record value is `{"id", "type", "occurred_at", "data"}` (`pkg/events.Envelope`):
- `id`: unique event ID (UUID), for logs and deduplication.
- `type`: the topic name.
- `data`: the event payload, one struct per topic in `pkg/events`.

The record key is the entity the consumer orders by (course ID for course events, user ID for per-user events), so related events share a partition.

### `course.published` is a snapshot

`course.published` carries the course title, its published lessons and a `version`, not a delta. Content emits it whenever a published course changes: publish, edit while published, and any lesson create, update or delete in a published course. Core replaces its cached copy if the snapshot's `version` is newer, so redelivered or overtaken snapshots change nothing.

`version` is a per-course counter (`courses.snapshot_version`), increased when the snapshot is taken. Every write that emits a snapshot holds the course row lock (lesson writes take it first with `FOR UPDATE`; a course update holds it through its `UPDATE`), so concurrent edits of one course are serialized and the counter follows commit order. It lives on the course, not in the outbox, so recreating the outbox table cannot make new snapshots look old.

Unpublishing (back to draft) emits nothing: Core keeps the last snapshot, and enrolled students keep their progress and can still record it for that snapshot's lessons.

### Deletions

Content emits `course.deleted` and `lesson.deleted` (key: course ID) in the delete transaction, for drafts too, since Core may hold a snapshot from before an unpublish.
- `course.deleted` carries the next snapshot `version`. Core keeps the cache row as a tombstone (`deleted_at`) with that version, and removes the course's cached lessons, enrollments and progress. A late `course.published` is older than the tombstone and is ignored; a late `user.enrolled` for a tombstoned course is dropped.
- `lesson.deleted`: Core removes the lesson from its cache (so no new progress is accepted, also in a course back in draft, which emits no snapshots), deletes its progress, and keeps a lesson tombstone (`course_cache_deleted_lessons`). The two topics are not ordered against each other, so a snapshot taken before the deletion can be applied after it; its copy of the lesson is skipped.
- Races in Core: a progress write holds the cached lesson `FOR SHARE`, and deletions remove cached lessons before progress, so a write racing a deletion either finishes first (and is cleaned up) or finds no lesson. `user.enrolled` and `course.deleted` take a per-course advisory lock, which matters once Core runs several replicas.

### Consumers

`pkg/kafka.Consume` runs a consumer group, handles records one at a time, and commits offsets only after the handler succeeded or the record was dead-lettered.

Dead letters: each consumer group has one dead-letter topic, `<group>.dlt` (`core.dlt`, `content.dlt`), created by its service at startup. A record goes there with its original key and value plus headers naming the source topic, partition, offset, the error and the attempt count:
- at once, if it is not a valid envelope, its topic has no handler, or its payload does not decode;
- after 8 attempts with backoff (about a minute), if the handler keeps failing.

If the copy is too large for the dead-letter topic, it is sent without its value (header `dlt.value_dropped`); the source coordinates still locate the original while the source topic retains it.

The retry bound is a trade-off. It keeps one bad record from stopping its partition, and limits how long a failing handler blocks group rebalances (a blocked member is evicted after the rebalance timeout, about a minute). The price: if a dependency such as the database is down for longer, the records handled meanwhile are dead-lettered and must be replayed by producing them back to their source topic; handlers are idempotent, so replaying is safe. Dead-lettering itself is retried until Kafka accepts the record, so nothing is committed before its copy is safe.

## Consequences

- Sync paths never wait on Kafka; events are delayed, not lost, while it is down.
- Each producing service gets an `outbox` table and a relay goroutine. With several replicas, `SKIP LOCKED` lets relays share the work, but per-key ordering then relies on `version` checks in consumers.
- Repositories write outbox rows in the transaction of the change they persist.
- Core's copies of enrollments and course metadata are eventually consistent: a progress request right after enrolling can fail until `user.enrolled` arrives (usually within a second).
