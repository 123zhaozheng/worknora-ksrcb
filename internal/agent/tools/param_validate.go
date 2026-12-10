package tools

// ValidationError describes a specific parameter validation failure.
type ValidationError struct {
	Param   string // parameter name (or "" for top-level errors)
	Message string // human-readable error description
}
