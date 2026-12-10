package interfaces

import (
	"errors"
)

// ErrPlacementConflict is returned when the session's pin changed between the
// caller's read and the placement transaction. Re-read the session and decide again.
var ErrPlacementConflict = errors.New("sandbox placement conflict")

// ErrSessionRetired is returned when the session is being deleted (or its
// owner was). It may never get a sandbox placement again.
var ErrSessionRetired = errors.New("sandbox: session is retired")
