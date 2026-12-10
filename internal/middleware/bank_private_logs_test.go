package middleware

import "testing"

func TestBankPrivateLogPath(t *testing.T) {
	for _, tc := range []struct{ tpl, path, out string }{
		{"/api/v1/knowledge-bases/:id/bank-publication", "/api/v1/knowledge-bases/synthetic-id/bank-publication", "/api/v1/knowledge-bases/:id/bank-publication"},
		{"/api/v1/bank/reading/:id/search", "/api/v1/bank/reading/synthetic-id/search", "/api/v1/bank/reading/:id/search"},
		{"/bank-mcp/:id", "/bank-mcp/synthetic-grant", "/bank-mcp/:id"},
		{"", "/bank-mcp/unknown", "/bank-mcp/[private]"},
		{"/api/v1/bank/connector-grants/:id", "/api/v1/bank/connector-grants/synthetic-id", "/api/v1/bank/connector-grants/:id"},
		{"/r/:token", "/r/synthetic-capability", "/r/:token"},
		{"", "/r/synthetic-capability", "/r/[private]"},
		{"", "/api/v1/knowledge-suffix", "/api/v1/knowledge-suffix"},
		{"/health", "/health", "/health"},
	} {
		got, hidden := bankPrivateLogPath(tc.tpl, tc.path)
		private := tc.path != tc.out
		if got != tc.out || hidden != private {
			t.Errorf("%s: got %q,%t, want %q,%t", tc.tpl, got, hidden, tc.out, private)
		}
	}
}
