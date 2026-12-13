package middleware

import "testing"

func TestBankPrivateLogPath(t *testing.T) {
	for _, tc := range []struct{ tpl, path, out string }{
		{"/api/v1/knowledge-bases/:id/bank-publication", "/api/v1/knowledge-bases/synthetic-id/bank-publication", "/api/v1/knowledge-bases/:id/bank-publication"},
		{"/api/v1/bank/reading/:id/search", "/api/v1/bank/reading/synthetic-id/search", "/api/v1/bank/reading/:id/search"},
		{"/api/v1/models/:id/credentials", "/api/v1/models/test-model/credentials", "/api/v1/models/:id/credentials"},
		{"", "/api/v1/initialization/remote/check", "/api/v1/initialization/[private]"},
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
	for _, route := range []string{"/api/v1/models", "/api/v1/bank/space/admin/model-discovery", "/api/v1/initialization/rerank/check"} {
		if template, private := bankPrivateLogPath(route, route); !private || template != route {
			t.Errorf("expected metadata only for %s", route)
		}
	}
}
