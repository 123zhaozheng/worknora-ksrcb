package sandbox

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func globalTestConfig() *Config {
	cfg := &Config{
		Type:             SandboxTypeE2B,
		DefaultTimeout:   60 * time.Second,
		E2BAPIKey:        "global-key",
		E2BAPIURL:        "https://global.e2b.dev",
		E2BSandboxDomain: "global.domain",
		E2BTemplate:      "global-template",
		E2BSandboxTTL:    10 * time.Minute,
		E2BHTTPTimeout:   30 * time.Second,
	}
	cfg.Network = resolveNetworkPolicy(nil)
	return cfg
}

// completeE2BTenantConfig is the minimum a named E2B config must carry now that
// nothing is inherited.
func completeE2BTenantConfig() *types.TenantSandboxConfig {
	return &types.TenantSandboxConfig{
		SandboxType: "e2b",
		E2B: &types.E2BSandboxConfig{
			APIKey:     "tenant-key",
			TemplateID: "tenant-template",
		},
	}
}

// completeCubeTenantConfig is the minimum a named Cube config must carry now that nothing is inherited.
func completeCubeTenantConfig() *types.TenantSandboxConfig {
	return &types.TenantSandboxConfig{
		SandboxType: "cube",
		Cube: &types.CubeSandboxConfig{
			APIURL:        "https://203.0.113.20",
			ProxyURL:      "https://203.0.113.21",
			SandboxDomain: "cube.app",
			TemplateID:    "tpl-1",
		},
	}
}

// A nil tenant config means "the deployment default backend", which is the one
// path where the baseline is used as-is.

func TestDefaultConfigMaterializesNetworkDefaults(t *testing.T) {
	got := DefaultConfig()

	require.NotNil(t, got.Network.AllowInternetAccess)
	require.True(t, *got.Network.AllowInternetAccess)
	require.NotNil(t, got.Network.AllowPublicTraffic)
	require.False(t, *got.Network.AllowPublicTraffic)
}

// The point of the whole design: a named config never picks up the deployment's
// endpoint, domain or key, so what it does not state it does not get.

// E2B rejects a create whose allowOut names a domain unless denyOut carries an
// explicit deny-all; it does not accept allow_internet_access=false as a
// substitute. Since DenyEgressByDefault means exactly "install a 0.0.0.0/0
// deny-all", the resolver has to materialise that entry, or ticking the box the
// validator recommends produces a payload the provider refuses.

// The entry is the resolved form of DenyEgressByDefault, so an egress-open
// policy must not acquire it.

// A leftover sub-struct from the deployment's other provider must not survive
// either, or a cube config would silently answer with e2b coordinates.

// Tuning fields fall back to the built-in constants, never to the deployment's:
// "inherits nothing" would be a much weaker rule with an exception here.

// A blank host must come out of config resolution already pointing at the
// daemon the Docker CLI would use, because that resolved value is what the
// connectivity check dials. Leaving it empty here is what made the check fail
// on a Colima or Docker Desktop host, where /var/run/docker.sock is absent.

// The same bar has to apply to a host nobody typed. A blank field is filled in
// from DOCKER_HOST, and on a deployment pointed at a plaintext daemon that
// resolved value is what gets dialled — so validating only the stored string
// would accept a config that cannot work and say so only at the first sandbox.

// A resolved host is still only a daemon endpoint, so it answers to the same
// outbound policy an explicitly typed one does.

// A missing image is a field the admin can see and fix in the form, so it must
// still be reported ahead of anything about the daemon endpoint.

func TestEffectiveTemplateIDPerProvider(t *testing.T) {
	require.Equal(t, "e2b-tpl", EffectiveTemplateID(&Config{
		Type: SandboxTypeE2B, E2BTemplate: "e2b-tpl", CubeTemplate: "cube-tpl",
	}))
	require.Equal(t, "cube-tpl", EffectiveTemplateID(&Config{
		Type: SandboxTypeCube, E2BTemplate: "e2b-tpl", CubeTemplate: "cube-tpl",
	}))
	require.Empty(t, EffectiveTemplateID(&Config{Type: SandboxTypeDisabled}))
	require.Empty(t, EffectiveTemplateID(nil))
}

func TestSkillOwnerFingerprintForDocker(t *testing.T) {
	require.Empty(t, SkillOwnerFingerprint(&types.TenantSandboxConfig{SandboxType: "docker"}),
		"a docker type with no daemon block cannot own a snapshot")
	require.Empty(t, SkillOwnerFingerprint(&types.TenantSandboxConfig{SandboxType: "disabled"}))

	got := SkillOwnerFingerprint(&types.TenantSandboxConfig{
		SandboxType: "docker",
		Docker: &types.DockerSandboxConfig{
			Image: "img", Host: "unix:///var/run/docker.sock", TLSCertPath: "/certs",
		},
	})
	require.Equal(t, SkillImageFingerprint("docker", "/certs", "unix:///var/run/docker.sock"), got)
}

// SkillImageActive is what the agent side asks before telling a model about an
// installed skill, so it must agree with the template ResolveEffectiveConfig
// actually boots. Any disagreement means either skills that are announced and
// cannot run, or skills that are in the image and hidden.
func TestSkillImageActiveAgreesWithTheResolvedTemplate(t *testing.T) {
	global := DefaultConfig()
	cube := func() *types.TenantSandboxConfig {
		return &types.TenantSandboxConfig{
			SandboxType: "cube",
			Cube: &types.CubeSandboxConfig{
				APIURL: "https://203.0.113.10", ProxyURL: "https://203.0.113.11",
				SandboxDomain: "cube.example.com", APIKey: "key-1", TemplateID: "tpl-base",
			},
		}
	}
	fp := SkillImageFingerprint("cube", "key-1", "https://203.0.113.10")

	cases := map[string]struct {
		config *types.TenantSandboxConfig
		want   bool
	}{
		"snapshot owned by the live credentials": {
			config: func() *types.TenantSandboxConfig {
				cfg := cube()
				cfg.SkillImage = &types.SkillImageConfig{SnapshotID: "snap-1", OwnerFingerprint: fp}
				return cfg
			}(),
			want: true,
		},
		"snapshot from another account": {
			config: func() *types.TenantSandboxConfig {
				cfg := cube()
				cfg.SkillImage = &types.SkillImageConfig{
					SnapshotID: "snap-1", OwnerFingerprint: "another-account",
				}
				return cfg
			}(),
			want: false,
		},
		"snapshot with no recorded owner": {
			config: func() *types.TenantSandboxConfig {
				cfg := cube()
				cfg.SkillImage = &types.SkillImageConfig{SnapshotID: "snap-1"}
				return cfg
			}(),
			want: false,
		},
		"no snapshot yet": {
			config: cube(),
			want:   false,
		},
		"backend that cannot snapshot": {
			config: &types.TenantSandboxConfig{
				SandboxType: "disabled",
				SkillImage: &types.SkillImageConfig{
					SnapshotID: "snap-1", OwnerFingerprint: fp,
				},
			},
			want: false,
		},
		"docker snapshot owned by the live daemon": {
			config: &types.TenantSandboxConfig{
				SandboxType: "docker",
				Docker: &types.DockerSandboxConfig{
					Image: "weknora/sandbox:base",
					Host:  "unix:///var/run/docker.sock",
				},
				SkillImage: &types.SkillImageConfig{
					SnapshotID: "weknora-skill/weknora-sk-cfg1-g1",
					OwnerFingerprint: SkillImageFingerprint(
						"docker", "", "unix:///var/run/docker.sock",
					),
				},
			},
			want: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			active := SkillImageActive(tc.config)
			require.Equal(t, tc.want, active)

			eff, err := ResolveEffectiveConfig(tc.config, global)
			require.NoError(t, err)
			booted := EffectiveTemplateID(eff)
			if active {
				require.Equal(t, tc.config.SkillImage.SnapshotID, booted)
				return
			}
			if tc.config.SkillImage != nil && tc.config.SkillImage.SnapshotID != "" {
				require.NotEqual(t, tc.config.SkillImage.SnapshotID, booted,
					"a skill declared unusable must not be the image the session boots")
			}
		})
	}

	require.False(t, SkillImageActive(nil))
}

func TestSkillImageFingerprintIsStableAndDiscriminating(t *testing.T) {
	a := SkillImageFingerprint("cube", "key-1", "https://a.example.com")
	require.Equal(t, a, SkillImageFingerprint("cube", "key-1", "https://a.example.com"))
	require.NotEqual(t, a, SkillImageFingerprint("cube", "key-2", "https://a.example.com"))
	require.NotEqual(t, a, SkillImageFingerprint("e2b", "key-1", "https://a.example.com"))
}

func TestParseSandboxTypeAcceptsHost(t *testing.T) {
	got, err := ParseSandboxType("host")
	require.NoError(t, err)
	require.Equal(t, SandboxTypeHost, got)
}

// host carries no endpoint or credential, so a bare config is complete.
func TestHostConfigNeedsNoProviderFields(t *testing.T) {
	require.Empty(t, MissingRequiredFields(&Config{Type: SandboxTypeHost}))
}
