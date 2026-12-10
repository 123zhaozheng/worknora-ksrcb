package api

import (
	"context"
	"testing"
)

func TestUsageAttributionEmptyOutsideSessions(t *testing.T) {
	// Calls without session or principal context (document parsing, title
	// generation, background jobs) must keep the usage line byte-identical.
	if got := usageAttribution(context.Background()); got != "" {
		t.Fatalf("expected empty suffix, got %q", got)
	}
}
