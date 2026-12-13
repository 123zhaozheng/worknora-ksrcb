package router

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestBankOriginalFiles(test *testing.T) {
	runBankSearch(test, func(test *testing.T, fixture *bankSearchFixture) {
		test.Setenv("LOCAL_STORAGE_BASE_DIR", test.TempDir())
		test.Setenv("STORAGE_TYPE", "local")
		test.Setenv("SYSTEM_SIGNING_KEY", "")
		test.Setenv("SYSTEM_AES_KEY", "weknora-test-aes-key-32bytes!!!")
		database := fixture.db
		require.NoError(test, database.AutoMigrate(&types.StoredResource{}, &types.ResourceBinding{}))
		owner := fixture.user(test, "owner", false)
		editor := fixture.user(test, "editor", false)
		library := fixture.library(test, owner, "受限库")
		other := fixture.library(test, owner, "普通库")
		fixture.grant(test, owner, library, bankspace.SubjectUser, editor.UserID, bankspace.LevelEdit)
		document := fixture.document(test, library, "原件", types.DocumentControl{})
		ordinary := fixture.document(test, other, "其他原件", types.DocumentControl{})
		tenant := &types.Tenant{ID: owner.TenantID}
		root := fmt.Sprintf("local://%d/", tenant.ID)
		physical := root + "docs/source.pdf"
		resource := &types.StoredResource{
			Handle: "AbCdEfGhIjKlMnOpQrStUv", TenantID: tenant.ID, Provider: "local",
			PhysicalPath: types.BuildStorageBackendPath("archive", physical), StorageBackendID: "archive",
		}
		reference := types.BuildResourcePath(resource.Handle)
		require.NoError(test, database.Create(resource).Error)
		binding := &types.ResourceBinding{ResourceID: resource.ID, TenantID: tenant.ID,
			OwnerType: types.ResourceOwnerKnowledge, OwnerID: document.ID, Relation: types.ResourceRelationSourceFile}
		require.NoError(test, database.Create(binding).Error)
		require.NoError(test, database.Model(ordinary).Update("file_path", root+"other.pdf").Error)
		policy := &bankspace.Governance{KBID: library.ID, TenantID: tenant.ID, Revision: 1, Output: true, RestrictDownload: true}
		require.NoError(test, database.Create(policy).Error)

		catalog := &stubResourceCatalog{resource: resource}
		tenants := &stubTenantService{get: func(context.Context, uint64) (*types.Tenant, error) {
			return tenant, nil
		}}
		opened := 0
		storage := &stubFileService{getFile: func(context.Context, string) (io.ReadCloser, error) {
			opened++
			return io.NopCloser(strings.NewReader("fixture")), nil
		}}
		engine := gin.New()
		engine.Use(bankFilePolicy(fixture.space))
		serveResourceGrants(engine, catalog, tenants, storage, nil)
		serveFilesWithResources(engine, storage, nil, catalog)
		servePresignedFiles(engine, tenants, nil)
		enabled := true
		servePresignedPreview(engine, &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}, nil, catalog)
		tenantContext := context.WithValue(test.Context(), types.TenantInfoContextKey, tenant)
		machine := types.WithTenantAPIKeyScope(tenantContext, types.TenantAPIKeyScope{FullAccess: true})
		web := func(actor bankspace.Actor) context.Context {
			caller := types.WithCaller(tenantContext, types.Caller{TenantID: actor.TenantID, UserID: actor.UserID, Role: types.TenantRoleAdmin})
			principal := types.WithPrincipal(caller, types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID})
			return types.WithPrincipalAuthSource(principal, types.AuthSourceWeb)
		}
		check := func(ctx context.Context, method, target string, expected int) *httptest.ResponseRecorder {
			test.Helper()
			before := opened
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, httptest.NewRequestWithContext(ctx, method, target, nil))
			require.Equal(test, expected, response.Code)
			if expected != http.StatusOK {
				require.Equal(test, before, opened)
				require.Empty(test, response.Body.String())
				require.Equal(test, "private, no-store", response.Header().Get("Cache-Control"))
			}
			return response
		}
		proxy := func(location string) string { return "/files?file_path=" + url.QueryEscape(location) }
		for _, location := range []string{reference, physical, resource.PhysicalPath, root + "docs/./source.pdf"} {
			check(machine, http.MethodGet, proxy(location), http.StatusForbidden)
		}
		check(web(editor), http.MethodGet, proxy(reference), http.StatusForbidden)
		allowed := check(web(owner), http.MethodGet, proxy(reference), http.StatusOK)
		require.Equal(test, "fixture", allowed.Body.String())
		require.Equal(test, "private, no-store", allowed.Header().Get("Cache-Control"))
		check(web(owner), http.MethodGet, "/api/v1/files/presigned-preview?file_path="+url.QueryEscape(reference), http.StatusForbidden)
		signed, err := secutils.SignFileURL("https://example.invalid", physical, tenant.ID, time.Hour)
		require.NoError(test, err)
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			check(test.Context(), method, "/r/short-grant", http.StatusForbidden)
			check(test.Context(), method, signed, http.StatusForbidden)
		}
		for _, location := range []string{root + "other.pdf", root + "exports/image.png", root + "docs/unrelated.pdf"} {
			response := check(machine, http.MethodGet, proxy(location), http.StatusOK)
			require.Equal(test, "public, max-age=86400", response.Header().Get("Cache-Control"))
		}
		require.NoError(test, database.Model(binding).Update("relation", types.ResourceRelationExtractedImage).Error)
		check(machine, http.MethodGet, proxy(reference), http.StatusOK)
		check(test.Context(), http.MethodGet, "/r/short-grant", http.StatusOK)
		require.NoError(test, database.Create(&types.ResourceBinding{ResourceID: resource.ID, TenantID: tenant.ID,
			OwnerType: types.ResourceOwnerKnowledge, OwnerID: ordinary.ID, Relation: types.ResourceRelationSourceFile}).Error)
		check(machine, http.MethodGet, proxy(reference), http.StatusOK)
		require.NoError(test, database.Model(document).Update("file_path", reference).Error)
		check(machine, http.MethodGet, proxy(physical), http.StatusForbidden)
		require.NoError(test, database.Model(document).Update("file_path", physical).Error)
		check(machine, http.MethodGet, proxy(reference), http.StatusForbidden)
		check(machine, http.MethodGet, proxy(physical), http.StatusForbidden)
		require.NoError(test, database.Model(policy).Update("restrict_download", false).Error)
		check(machine, http.MethodGet, proxy(reference), http.StatusOK)
		require.NoError(test, database.Model(policy).Updates(map[string]any{"output": false, "restrict_download": true}).Error)
		check(machine, http.MethodGet, proxy(reference), http.StatusOK)
		check(test.Context(), http.MethodHead, "/r/short-grant", http.StatusOK)
		cancelled, cancel := context.WithCancel(machine)
		cancel()
		check(cancelled, http.MethodGet, proxy(reference), http.StatusServiceUnavailable)
	})
}
