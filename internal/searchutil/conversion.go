package searchutil

// ConvertWebResultOption configures ConvertWebSearchResults behavior.
type ConvertWebResultOption func(*convertWebResultOptions)

type convertWebResultOptions struct {
	seqFunc func(idx int) int
}
