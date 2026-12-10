package sandbox

import (
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"testing"
)

func TestBankDistributionHasNoExecutionBackend(t *testing.T) {
	for _, kind := range []string{"docker", "e2b", "cube", "local"} {
		if _, e := NewManagerFromType(kind, ""); !errors.Is(e, ErrSandboxDisabled) {
			t.Errorf("manager %s: %v", kind, e)
		}
		if _, e := NewRemoteClientForCheck(&Config{Type: SandboxType(kind)}); !errors.Is(e, ErrSandboxDisabled) {
			t.Errorf("probe %s: %v", kind, e)
		}
		if _, e := ResolveEffectiveConfig(&types.TenantSandboxConfig{SandboxType: kind}, DefaultConfig()); !errors.Is(e, ErrSandboxDisabled) {
			t.Errorf("config %s: %v", kind, e)
		}
	}
}
