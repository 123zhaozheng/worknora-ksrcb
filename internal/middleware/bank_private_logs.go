package middleware

import "strings"

// bankPrivateLogPath protects material before authentication, so its decision
// cannot rely on an untrusted workspace ID, a bank flag, or a successful
// resource lookup. Keep route templates, status and timings, not identifiers,
// input, response bodies, URL query values or errors that may quote content.
func bankPrivateLogPath(template, path string) (string, bool) {
	for _, root := range []string{
		"/api/v1/bank", "/api/v1/knowledge", "/api/v1/knowledge-bases",
		"/api/v1/models", "/api/v1/initialization",
		"/api/v1/knowledge-search", "/api/v1/knowledge-chat", "/api/v1/agent-chat",
		"/api/v1/wiki", "/api/v1/wiki-search", "/api/v1/chunks", "/api/v1/files",
		"/api/v1/embed", "/api/v1/sessions", "/api/v1/shared-knowledge-bases",
		"/mcp", "/bank-mcp", "/files", "/r",
	} {
		if path == root || strings.HasPrefix(path, root+"/") {
			if template == root || strings.HasPrefix(template, root+"/") {
				return template, true
			}
			return root + "/[private]", true
		}
	}
	return path, false
}
