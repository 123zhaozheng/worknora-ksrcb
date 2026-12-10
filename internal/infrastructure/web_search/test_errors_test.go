package web_search

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestEmptyTestResultsError_DuckDuckGo(t *testing.T) {
	err := EmptyTestResultsError(string(types.WebSearchProviderTypeDuckDuckGo), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "duckduckgo returned 0 results") {
		t.Fatalf("unexpected message: %q", err.Error())
	}
}

func TestEmptyTestResultsError_Keenable(t *testing.T) {
	err := EmptyTestResultsError(string(types.WebSearchProviderTypeKeenable), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "keenable returned 0 results") {
		t.Fatalf("unexpected message: %q", msg)
	}
	if !strings.Contains(msg, "rate-limited") {
		t.Fatalf("keenable message should hint at the keyless rate limit: %q", msg)
	}
}

func TestEmptyTestResultsError_Exa(t *testing.T) {
	err := EmptyTestResultsError(string(types.WebSearchProviderTypeExa), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "exa returned 0 results") {
		t.Fatalf("unexpected message: %q", msg)
	}
	if !strings.Contains(msg, "API key") || !strings.Contains(msg, "quota") || !strings.Contains(msg, "proxy") {
		t.Fatalf("exa message should include actionable connection checks: %q", msg)
	}
}

func TestEmptyTestResultsError_APIKeyProviders(t *testing.T) {
	err := EmptyTestResultsError(string(types.WebSearchProviderTypeBing), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "API key") {
		t.Fatalf("bing message should mention API key: %q", err.Error())
	}
}

func TestFormatUnresponsiveEngines(t *testing.T) {
	got := formatUnresponsiveEngines([][]string{
		{"google", "timeout"},
		{"wikipedia"},
	})
	want := "unresponsive engines: google (timeout), wikipedia"
	if got != want {
		t.Fatalf("formatUnresponsiveEngines() = %q, want %q", got, want)
	}
}
