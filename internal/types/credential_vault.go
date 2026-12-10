package types

import (
	"errors"
)

var (
	// ErrCredentialConflict means this owner already saved that site and username.
	ErrCredentialConflict = errors.New("a saved credential for this site and username already exists")
	// ErrCredentialNotFound means the owner has no row with that id.
	ErrCredentialNotFound = errors.New("saved credential not found")
)
