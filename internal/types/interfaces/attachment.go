package interfaces

import (
	"errors"
)

// ErrAttachmentNotFound indicates that a reference is absent from the authorized inventory.
var ErrAttachmentNotFound = errors.New("attachment is not in this conversation")
