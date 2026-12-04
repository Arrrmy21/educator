// Package enrollment records which users are enrolled in which courses. Content is the
// source of truth for enrollment: the gateway asks it (through the internal check)
// before letting a request reach enrolled-only content.
package enrollment

import (
	"errors"
	"time"
)

// Enrollment is a user's enrollment in a course.
type Enrollment struct {
	UserID     string
	CourseID   string
	EnrolledAt time.Time
}

var (
	// ErrCourseNotFound is returned for a course that does not exist, is a draft, or was
	// deleted: students can neither enroll in it nor ask about it.
	ErrCourseNotFound = errors.New("course not found")
	// ErrAlreadyEnrolled is returned when the user is already enrolled in the course.
	ErrAlreadyEnrolled = errors.New("already enrolled")
	// ErrInvalidUser is returned for a user ID that is not a UUID. The gateway only sends
	// IDs from validated tokens, so this means a misrouted or misconfigured request.
	ErrInvalidUser = errors.New("invalid user id")
)

// View is the JSON form of a new enrollment.
type View struct {
	CourseID   string    `json:"course_id"`
	EnrolledAt time.Time `json:"enrolled_at"`
}

// NewView returns the JSON form of e.
func NewView(e Enrollment) View {
	return View{CourseID: e.CourseID, EnrolledAt: e.EnrolledAt}
}

// StatusView is the JSON form of the caller's enrollment status in a course.
type StatusView struct {
	CourseID   string     `json:"course_id"`
	Enrolled   bool       `json:"enrolled"`
	EnrolledAt *time.Time `json:"enrolled_at,omitempty"`
}

// NewStatusView returns the status JSON for courseID; e is nil when not enrolled.
func NewStatusView(courseID string, e *Enrollment) StatusView {
	v := StatusView{CourseID: courseID}
	if e != nil {
		v.Enrolled, v.EnrolledAt = true, &e.EnrolledAt
	}
	return v
}
