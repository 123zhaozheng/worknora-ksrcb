package service

import "testing"

func TestBankRegistrationNeverPromotesByEmail(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	t.Setenv(BootstrapSystemAdminEmailEnv, "old@example.invalid")
	if shouldPromoteBootstrapSystemAdmin(t.Context(), nil, "old@example.invalid") {
		t.Fatal("bank promotion must not use an email")
	}
}
