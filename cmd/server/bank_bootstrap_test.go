package main

import (
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"testing"
)

func TestBankStartupNeverResolvesEmailBootstrap(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	t.Setenv(bootstrapEnvVar, "legacy@example.invalid")
	c := dig.New()
	queried := false
	require.NoError(t, c.Provide(func() interfaces.UserService { queried = true; return nil }))
	runStartupBootstrap(c)
	require.False(t, queried, "matching an old email must not promote after upgrade")
}
