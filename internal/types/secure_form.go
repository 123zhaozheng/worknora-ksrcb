package types

import (
	"errors"
	"regexp"
)

var (
	// ErrSecretHandleNotFound covers a handle that expired, was used up, or
	// belongs to another session or user: the caller cannot tell them apart.
	ErrSecretHandleNotFound = errors.New("secret handle not found or expired")
	// ErrCredentialUnavailable means the saved credential behind a handle was
	// deleted or can no longer be decrypted.
	ErrCredentialUnavailable = errors.New("saved credential is unavailable")

	errInvalidHost = errors.New(
		"must be a host name such as accounts.google.com, without scheme, path, port wildcard or credentials")
)

var (
	secureFormNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	secretHandlePattern   = regexp.MustCompile(`^cred_[1-9][0-9]{0,9}$`)
	hostLabelPattern      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)
