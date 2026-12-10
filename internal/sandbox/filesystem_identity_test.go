package sandbox

import (
	"context"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCubeFilesystemIdentityIsRequestScoped(t *testing.T) {
	for _, route := range []string{"/files?path=/workspace/a", "/filesystem.Filesystem/MakeDir"} {
		recorder := &recordingRoundTripper{}
		transport := &cubeFilesystemTransport{next: recorder}
		for _, maintenance := range []bool{false, true, false} {
			ctx := context.Background()
			user := DefaultSandboxExecUser
			if maintenance {
				ctx = withMaintenanceFilesystem(ctx)
				user = "root"
			}
			req := httptest.NewRequest(http.MethodGet, "https://sandbox.example"+route, nil).WithContext(ctx)
			req.Header.Set("Authorization", basicAuthorizationFor("root"))
			_, err := transport.RoundTrip(req)
			require.NoError(t, err)
			require.Equal(t, basicAuthorizationFor(user), recorder.request.Header.Get("Authorization"))
			require.Equal(t, basicAuthorizationFor("root"), req.Header.Get("Authorization"), "input request must not be mutated")
		}
	}
	for _, route := range []string{"/sandboxes", "/process.Process/Start"} {
		recorder := &recordingRoundTripper{}
		req := httptest.NewRequest(http.MethodPost, "https://sandbox.example"+route, nil)
		req.Header.Set("Authorization", "preserve-me")
		_, err := (&cubeFilesystemTransport{next: recorder}).RoundTrip(req)
		require.NoError(t, err)
		require.Equal(t, "preserve-me", recorder.request.Header.Get("Authorization"))
	}
}

func TestEnvdMaintenanceFilesystemIdentity(t *testing.T) {
	recorder := &recordingRoundTripper{}
	transport := NewEnvdCompatTransport(recorder, DefaultSandboxExecUser)
	req := httptest.NewRequest(http.MethodGet, "https://sandbox.example/files", nil).
		WithContext(withMaintenanceFilesystem(context.Background()))
	_, err := transport.RoundTrip(req)
	require.NoError(t, err)
	require.Equal(t, basicAuthorizationFor("root"), recorder.request.Header.Get("Authorization"))
}

func TestWorkspaceBootstrapDoesNotRemoveOrMoveFiles(t *testing.T) {
	root := t.TempDir()
	blocked := filepath.Join(root, "existing-file")
	require.NoError(t, os.WriteFile(blocked, []byte("keep this"), 0600))
	cmd := exec.Command("/bin/sh", "-c", workspaceBootstrapCommand(blocked))
	require.Error(t, cmd.Run())
	content, err := os.ReadFile(blocked)
	require.NoError(t, err)
	require.Equal(t, "keep this", string(content))
	link := filepath.Join(root, "link")
	require.NoError(t, os.Symlink(root, link))
	require.Error(t, exec.Command("/bin/sh", "-c", workspaceBootstrapCommand(link)).Run())
	_, err = os.Lstat(link)
	require.NoError(t, err)
	valid := filepath.Join(root, "space ' quote", "nested")
	require.NoError(t, exec.Command("/bin/sh", "-c", workspaceBootstrapCommand(valid)).Run())
	info, err := os.Stat(valid)
	require.NoError(t, err)
	require.True(t, info.IsDir())
}
