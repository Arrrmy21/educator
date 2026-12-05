// Package events holds the Kafka event contracts shared by producers and consumers:
// the envelope every record carries, and one payload struct per topic. See
// docs/adr/0005-transactional-outbox.md.
package events

import (
	"encoding/json"
	"fmt"
	"time"
)

// Envelope is the JSON value of every event record.
type Envelope struct {
	// ID is unique per event.
	ID string `json:"id"`
	// Type is the topic name.
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

// Parse decodes a record value into an envelope.
func Parse(value []byte) (Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(value, &env); err != nil {
		return Envelope{}, fmt.Errorf("decode event envelope: %w", err)
	}
	if env.ID == "" || env.Type == "" || len(env.Data) == 0 {
		return Envelope{}, fmt.Errorf("decode event envelope: missing id, type or data")
	}
	return env, nil
}

// Decode unmarshals the envelope's payload into T.
func Decode[T any](env Envelope) (T, error) {
	var data T
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return data, fmt.Errorf("decode %s payload: %w", env.Type, err)
	}
	return data, nil
}

// UserEnrolled is the payload of user.enrolled (key: user ID).
type UserEnrolled struct {
	UserID     string    `json:"user_id"`
	CourseID   string    `json:"course_id"`
	EnrolledAt time.Time `json:"enrolled_at"`
}

// CoursePublished is the payload of course.published (key: course ID): a snapshot of
// a published course and its published lessons, in order.
type CoursePublished struct {
	// Version grows with every snapshot of the course, in commit order; consumers keep
	// the snapshot with the highest version.
	Version  int64       `json:"version"`
	CourseID string      `json:"course_id"`
	Title    string      `json:"title"`
	Lessons  []LessonRef `json:"lessons"`
}

// LessonRef is a published lesson in a CoursePublished snapshot.
type LessonRef struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	SortOrder int    `json:"sort_order"`
}

// CourseDeleted is the payload of course.deleted (key: course ID). Version continues
// the course's snapshot versions, so it is newer than every course.published of the
// course and a late snapshot cannot bring the course back.
type CourseDeleted struct {
	Version   int64     `json:"version"`
	CourseID  string    `json:"course_id"`
	DeletedAt time.Time `json:"deleted_at"`
}

// LessonDeleted is the payload of lesson.deleted (key: course ID).
type LessonDeleted struct {
	LessonID  string    `json:"lesson_id"`
	CourseID  string    `json:"course_id"`
	DeletedAt time.Time `json:"deleted_at"`
}

// MediaUploaded is the payload of media.uploaded (key: media ID): a video was uploaded
// and waits to be transcoded. Media produces and consumes it, so transcoding runs off
// the request path.
type MediaUploaded struct {
	MediaID string `json:"media_id"`
}

// MediaProcessed is the payload of media.processed (key: media ID): the final status of
// a media item, sent once per item. Images are ready at upload; videos become ready
// after transcoding, or failed. See docs/adr/0006-admin-web-pages.md.
type MediaProcessed struct {
	MediaID string `json:"media_id"`
	// Type is "video" or "image".
	Type string `json:"type"`
	// Status is "ready" or "failed".
	Status string `json:"status"`
}

// LessonCompleted is the payload of lesson.completed (key: user ID).
type LessonCompleted struct {
	UserID      string    `json:"user_id"`
	CourseID    string    `json:"course_id"`
	LessonID    string    `json:"lesson_id"`
	CompletedAt time.Time `json:"completed_at"`
}
