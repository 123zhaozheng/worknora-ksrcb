package router

import (
	"net/http"
	"testing"
)

func TestBankInteractiveRouteAdmissionUsesExactMethodAndTemplate(t *testing.T) {
	tests := []struct {
		method, route string
		want          bankRoutePlan
	}{
		{http.MethodGet, bankReadingPrefix + "/catalog", bankInteractive},
		{http.MethodGet, "/api/v1/bank/connector-grants", bankInteractive},
		{http.MethodPost, "/api/v1/bank/connector-grants", bankInteractive},
		{http.MethodDelete, "/api/v1/bank/connector-grants/:id", bankInteractive},
		{http.MethodPost, "/api/v1/bank/connector-grants/connections", bankInteractive},
		{http.MethodDelete, "/api/v1/bank/connector-grants/connections/:id", bankInteractive},
		{http.MethodPut, "/api/v1/bank/connector-grants/:id", bankLegacyScoped},
		{http.MethodPost, "/mcp/:endpoint_id", bankUnprovenDeploymentWide},
		{http.MethodPost, "/bank-mcp/:id", bankLegacyScoped},
		{http.MethodPost, bankOrdinaryScopedSearchPath, bankInteractive},
		{http.MethodGet, bankOrdinaryScopedSearchPath, bankLegacyScoped},
		{http.MethodPost, "/api/v1/knowledge-search", bankUnprovenTenantWide},
		{http.MethodGet, bankReadingPrefix + "/:id/sources/:document_id/citations/:chunk_id", bankInteractive},
		{http.MethodPost, bankReadingPrefix + "/:id/search", bankInteractive},
		{http.MethodGet, bankReadingPrefix + "/:id/search", bankLegacyScoped},
		{http.MethodPost, bankPublicationVersionPath + "/reconcile", bankInteractive},
		{http.MethodPost, bankPublicationVersionPath + "/arbitrary", bankLegacyScoped},
		{http.MethodHead, bankPublicationPath, bankLegacyScoped},
		{http.MethodGet, departmentLibrariesPath, bankInteractive},
		{http.MethodPost, departmentLibrariesPath, bankInteractive},
		{http.MethodPatch, departmentLibrariesPath + "/:id", bankInteractive},
		{http.MethodGet, departmentLibrariesPath + "/:id/readers", bankInteractive},
		{http.MethodPut, departmentLibrariesPath + "/:id/readers", bankInteractive},
		{http.MethodDelete, departmentLibrariesPath + "/:id", bankLegacyScoped},
		{http.MethodPost, departmentLibrariesPath + "/:id/readers", bankLegacyScoped},
		{http.MethodPut, "/api/v1/bank/access/policy", bankInteractive},
		{http.MethodPost, "/api/v1/bank/access/policy", bankLegacyScoped},
		{http.MethodPost, "/api/v1/agent-chat/:session_id", bankUnprovenTenantWide},
		{http.MethodGet, "/api/v1/knowledge/search", bankLegacyScoped},
		{http.MethodGet, "/api/v1/knowledge-bases/:id", bankLegacyScoped},
		{http.MethodPost, "/api/v1/knowledge-bases/copy", bankNativeOrdinaryCopy},
		{http.MethodGet, "/api/v1/knowledge-bases/copy", bankLegacyScoped},
	}
	for _, tc := range tests {
		if got := classifyBankRoute(tc.method, tc.route); got != tc.want {
			t.Errorf("%s %s: class %d, want %d", tc.method, tc.route, got, tc.want)
		}
	}
}

func TestBankCapabilityGETAndHEADUseTheSamePrivacyBoundary(t *testing.T) {
	for _, route := range []string{"/api/v1/files/presigned", "/r/:token"} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			if !bankCapabilityAlias(method, route) || classifyBankRoute(method, route) != bankUnprovenDeploymentWide {
				t.Errorf("missing capability privacy for %s %s", method, route)
			}
		}
		if bankCapabilityAlias(http.MethodPost, route) {
			t.Errorf("wrong method matched capability alias %s", route)
		}
	}
	if bankCapabilityAlias(http.MethodHead, "/r/:token/other") || bankCapabilityAlias(http.MethodHead, "/health") {
		t.Fatal("unrelated HEAD route classified as a capability alias")
	}
}
