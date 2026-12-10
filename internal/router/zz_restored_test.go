package router

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

func mustLookupAPIKeyPolicy(
	t *testing.T,
	g *rbacGuards,
	method string,
	path string,
) middleware.APIKeyRoutePolicy {
	t.Helper()
	policy, ok := g.apiKeyAuthorizer.Lookup(method, path)
	if !ok {
		t.Fatalf("missing API-key policy for %s %s", method, path)
	}
	return policy
}

func policyHasCapability(policy middleware.APIKeyRoutePolicy, cap types.APIKeyCapability) bool {
	for _, got := range policy.Capabilities {
		if got == cap {
			return true
		}
	}
	return false
}
