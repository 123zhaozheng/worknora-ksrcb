package types

import (
	"errors"
	"fmt"
)

var (
	// ErrMemoryConflict indicates memory changed before a proposal could be applied.
	ErrMemoryConflict = errors.New("memory changed; reload before applying this proposal")
	// ErrMemoryExtractionLeaseLost rejects a worker that no longer owns its lease.
	ErrMemoryExtractionLeaseLost = errors.New("memory extraction lease lost")
)

// ErrMemoryPreviouslyForgotten blocks a write whose content or source was rejected.
var ErrMemoryPreviouslyForgotten = errors.New("memory: previously forgotten by the user")

// ErrMemoryGenerationChanged discards work whose inputs predate a clear.
var ErrMemoryGenerationChanged = fmt.Errorf("memory was cleared: %w", ErrMemoryConflict)
