package types

import (
	"errors"
)

// ErrEnvVarNotFound reports that a principal has no own value stored for the
// requested variable. Callers turn it into a 404 rather than a failure.
var ErrEnvVarNotFound = errors.New("env var not found")
