package router

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"
)

type bankPublicationHTTPNative struct {
	interfaces.KnowledgeService
	dispatched int
}

func (n *bankPublicationHTTPNative) DispatchBankPublication(ctx context.Context, s bankpublication.Store, sc bankpublication.Scope, id string, version int64) error {
	return s.WithApprovedText(ctx, sc, id, version, func(tx *gorm.DB, text bankpublication.ApprovedText) error {
		n.dispatched++
		return nil
	})
}

func TestBankPublicationPrivateQueueAndRevisionHTTP(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "bank-publication-http.sqlite")), &gorm.Config{Logger: glog.Discard})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	for _, name := range []string{"000055_bank_publication.up.sql", "000056_bank_publication_text_source.up.sql"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "migrations", "sqlite", name))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(b)).Error)
	}
	for _, sql := range []string{
		"CREATE TABLE knowledges(id VARCHAR(36) PRIMARY KEY, tenant_id BIGINT, knowledge_base_id VARCHAR(36), folder_path TEXT, type TEXT, source TEXT, channel TEXT, parse_status TEXT, enable_status TEXT, deleted_at DATETIME)",
		"CREATE TABLE chunks(id VARCHAR(36) PRIMARY KEY, tenant_id BIGINT, knowledge_base_id VARCHAR(36), knowledge_id VARCHAR(36), deleted_at DATETIME, is_enabled BOOLEAN, index_status TEXT, chunk_type TEXT)",
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	a, reviewer, reader := uuid.NewString(), uuid.NewString(), uuid.NewString()
	kb := &types.KnowledgeBase{ID: uuid.NewString(), TenantID: 88}
	server := gin.New()
	native := &bankPublicationHTTPNative{}
	guard := func(role types.OrgMemberRole) gin.HandlerFunc {
		return func(c *gin.Context) {
			// Synthetic authenticator for this router fixture only. The real
			// adapter requires the same binding plus bankaccess HTTP identity.
			user := c.GetHeader("X-Fixture-User")
			ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: kb.TenantID, UserID: user, Role: types.TenantRoleContributor})
			grant, err := access.ResolveKB(ctx, access.KBRequest{Caller: types.CallerFromContext(ctx)}, kb, role, nil, nil)
			require.NoError(t, err)
			c.Set(middleware.KBAccessContextKey, grant)
			c.Request = c.Request.WithContext(grant.Context(ctx))
		}
	}
	RegisterBankPublicationRoutes(server.Group("/api/v1"), BankPublicationOptions{
		DB: db, Native: native, ReadGuard: guard(types.OrgRoleViewer), WriteGuard: guard(types.OrgRoleEditor),
		Actor: func(ctx context.Context) (uint64, string, bool) {
			c := types.CallerFromContext(ctx)
			return c.TenantID, c.UserID, c.UserID != ""
		},
		Grants: func(_ context.Context, sc bankpublication.Scope) (bool, bool, bool, error) {
			return sc.ActorID == a, sc.ActorID == reviewer, sc.KBID == kb.ID, nil
		},
		Authorize: func(_ context.Context, _ *gorm.DB, sc bankpublication.Scope, p bankpublication.Permission) error {
			if (sc.ActorID == a && p == bankpublication.AuthorPermission) || (sc.ActorID == reviewer && p == bankpublication.ReviewPermission) {
				return nil
			}
			return bankpublication.ErrDenied
		},
	})
	base := "/api/v1/knowledge-bases/" + kb.ID + "/bank-publication"
	post := func(user, route, body, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, base+route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Fixture-User", user)
		req.Header.Set("Idempotency-Key", key)
		out := httptest.NewRecorder()
		server.ServeHTTP(out, req)
		return out
	}
	get := func(user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, base, nil)
		req.Header.Set("X-Fixture-User", user)
		out := httptest.NewRecorder()
		server.ServeHTTP(out, req)
		return out
	}
	const synthetic = "SYNTHETIC approval fixture"
	key := uuid.NewString()
	body := fmt.Sprintf(`{"title":"example","content":%q,"reviewer_id":%q}`, synthetic, reviewer)
	resp := post(a, "", body, key)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	require.Equal(t, "private, no-store", resp.Header().Get("Cache-Control"))
	require.Equal(t, http.StatusBadRequest, post(a, "", `{"title":"example","content":"okay","extra":"unsupported"}`, uuid.NewString()).Code)
	require.Equal(t, http.StatusRequestEntityTooLarge, post(a, "", strings.Repeat("x", maxDraftJSON+1), uuid.NewString()).Code)
	var out struct{ Data bankQueueRow }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
	require.True(t, out.Data.CanSubmit)
	require.False(t, out.Data.Active)
	require.Equal(t, http.StatusOK, post(a, "", body, key).Code)
	require.Equal(t, http.StatusConflict, post(a, "", strings.ReplaceAll(body, synthetic, "other"), key).Code)
	require.Equal(t, http.StatusForbidden, get(reader).Code)
	require.NotContains(t, get(reviewer).Body.String(), synthetic)
	require.Contains(t, get(a).Body.String(), synthetic)
	// A normal author discarding an unsubmitted private draft does not
	// share either its contents, identity, or withdrawal reason.
	discard := post(a, "", strings.ReplaceAll(body, synthetic, "private discarded notes"), uuid.NewString())
	require.Equal(t, http.StatusCreated, discard.Code)
	var private struct{ Data bankQueueRow }
	require.NoError(t, json.Unmarshal(discard.Body.Bytes(), &private))
	discardPath := fmt.Sprintf("/%s/versions/%d/withdraw", private.Data.RecordID, private.Data.Number)
	require.Equal(t, http.StatusOK, post(a, discardPath, `{"expected_revision":1,"reason":"private discard"}`, "").Code)
	assignedQueue := get(reviewer)
	require.Equal(t, http.StatusOK, assignedQueue.Code)
	require.NotContains(t, assignedQueue.Body.String(), private.Data.RecordID)
	require.NotContains(t, assignedQueue.Body.String(), "private discarded notes")
	require.NotContains(t, assignedQueue.Body.String(), "private discard")
	require.Contains(t, get(a).Body.String(), private.Data.RecordID)
	path := fmt.Sprintf("/%s/versions/%d/", out.Data.RecordID, out.Data.Number)
	require.Equal(t, http.StatusForbidden, post(a, path+"approve", `{"expected_revision":1}`, "").Code)
	require.Equal(t, http.StatusOK, post(a, path+"submit", `{"expected_revision":1}`, "").Code)
	require.Contains(t, get(reviewer).Body.String(), synthetic)
	require.Equal(t, http.StatusOK, post(reviewer, path+"return", `{"expected_revision":2,"reason":"clarify"}`, "").Code)
	require.Equal(t, http.StatusOK, post(a, path+"submit", `{"expected_revision":3}`, "").Code)
	require.Equal(t, http.StatusConflict, post(reviewer, path+"approve", `{"expected_revision":2}`, "").Code)
	require.Equal(t, http.StatusAccepted, post(reviewer, path+"approve", `{"expected_revision":4}`, "").Code)
	require.Equal(t, 1, native.dispatched)
	require.Equal(t, http.StatusConflict, post(reviewer, path+"reconcile", `{"expected_revision":5}`, "").Code)
	require.Equal(t, 2, native.dispatched)
	require.Contains(t, get(reviewer).Body.String(), `"status":"indexing"`)
}
