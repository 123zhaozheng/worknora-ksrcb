package interfaces

import (
	"context"
	"errors"
	"time"
)

// SessionRef identifies a session in every background-work interface.
type SessionRef struct {
	TenantID  uint64
	SessionID string
}

// ErrActivityLimit is returned by ActivityRegistry.Add when the session already
// holds kindCap live items of the same kind.
var ErrActivityLimit = errors.New("background: activity limit reached")

// ErrWorkNotFound is returned by a WorkHandler for an ID that does not exist in
// the given session. Handlers must use it for IDs owned by another session too.
var ErrWorkNotFound = errors.New("background: work not found in this session")

// NoticeRetention is how long an unacknowledged notice stays after FinishedAt.
const NoticeRetention = 24 * time.Hour

// BackgroundNotice is one completion notice waiting to be shown to the model.
type BackgroundNotice struct {
	ID         string // equals the activity ID
	Kind       string
	Text       string // model-facing text written by the feature; the feature bounds its length
	FinishedAt time.Time
}

// NoticeInbox holds completion notices until a persisted turn acknowledges them.
type NoticeInbox interface {
	// Push stores n unless a notice with the same ID already exists. Only the
	// first push for an ID returns first=true; later ones change nothing.
	Push(ctx context.Context, s SessionRef, n BackgroundNotice) (first bool, err error)
	// Pending returns unacknowledged notices finished within NoticeRetention,
	// oldest first.
	Pending(ctx context.Context, s SessionRef) ([]BackgroundNotice, error)
	// Ack deletes the given IDs. Unknown IDs are ignored.
	Ack(ctx context.Context, s SessionRef, ids []string) error
	// Clear deletes every notice of the session.
	Clear(ctx context.Context, s SessionRef) error
}
