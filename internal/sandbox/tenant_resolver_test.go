package sandbox

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type stubTenantConfigLoader struct {
	result ResolvedTenantSandboxConfig
	hits   int
}

func (s *stubTenantConfigLoader) Load(
	context.Context, uint64, string,
) (ResolvedTenantSandboxConfig, error) {
	s.hits++
	return s.result, nil
}

func newTestResolver(t *testing.T, loader TenantSandboxConfigLoader) (TenantSandboxResolver, Manager) {
	t.Helper()
	fallback := NewDisabledManager()
	resolver, err := NewTenantSandboxResolver(TenantSandboxResolverDeps{
		GlobalConfig: &Config{
			Type:           SandboxTypeE2B,
			DefaultTimeout: 60 * time.Second,
			E2BAPIKey:      "global-key",
			E2BAPIURL:      "https://203.0.113.30",
			E2BTemplate:    "global-template",
			E2BSandboxTTL:  time.Minute,
			E2BHTTPTimeout: 30 * time.Second,
		},
		DefaultManager: fallback,
		Loader:         loader,
		Store:          NewMemorySessionSandboxBindingStore(),
		Checker:        PermissiveSessionExistenceChecker{},
	})
	require.NoError(t, err)
	return resolver, fallback
}

func TestResolveEmptyConfigIDIsDisabled(t *testing.T) {
	resolver, _ := newTestResolver(t, &stubTenantConfigLoader{})

	mgr, err := resolver.Resolve(context.Background(), 42, "")

	require.NoError(t, err)
	require.Equal(t, SandboxTypeDisabled, mgr.GetType())
}

// A cordoned config must not produce a manager: the whole point of the cordon
// is that no new sandbox may be created on credentials about to be replaced.

// A missing config must fail loudly. Falling back to the global default would
// silently run the agent on a DIFFERENT backend than the one it was pointed at.

// Construction must not perform a Health round-trip (it happens per request).
// A tenant that chose E2B must fail at first use if that backend is unreachable,
// rather than substituting a different execution environment.

// Docker is a session-scoped backend like the MicroVM ones: it must resolve to
// a SessionBoundManager that advertises shell_exec and the session file store,
// not to the stateless DefaultManager it used to get.

// The image is this backend's template. Without it there is nothing to create a
// sandbox from, so the config must be refused up front rather than at the first
// execution.

// No caching: the loader is consulted on every Resolve, which is what makes a
// config change take effect on the next request with no invalidation step.
