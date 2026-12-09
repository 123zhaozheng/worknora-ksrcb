package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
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

type observedUploadBody struct {
	io.ReadCloser
	read func()
}

func (o observedUploadBody) Read(p []byte) (int, error) {
	o.read()
	return o.ReadCloser.Read(p)
}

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
	authorGranted := true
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
			return authorGranted && sc.ActorID == a, sc.ActorID == reviewer, sc.KBID == kb.ID, nil
		},
		Authorize: func(_ context.Context, _ *gorm.DB, sc bankpublication.Scope, p bankpublication.Permission) error {
			if (authorGranted && sc.ActorID == a && p == bankpublication.AuthorPermission) || (sc.ActorID == reviewer && p == bankpublication.ReviewPermission) {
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

	// The normal upload passes through the real registered route and the
	// same private draft, reviewer, and durable queue contract as JSON.
	t.Run("approved text upload", func(t *testing.T) {
		require.Contains(t, get(a).Body.String(), `"can_upload_text":true`)
		require.Contains(t, get(reviewer).Body.String(), `"can_upload_text":false`)
		metadata := fmt.Sprintf(`{"title":"现行对账流程","reviewer_id":%q}`, reviewer)
		build := func(user, name, meta, key string, data []byte) *http.Request {
			var b bytes.Buffer
			w := multipart.NewWriter(&b)
			require.NoError(t, w.WriteField("metadata", meta))
			f, err := w.CreateFormFile("file", name)
			require.NoError(t, err)
			_, err = f.Write(data)
			require.NoError(t, err)
			require.NoError(t, w.Close())
			req := httptest.NewRequest(http.MethodPost, base, bytes.NewReader(b.Bytes()))
			req.Header.Set("Content-Type", w.FormDataContentType())
			req.Header.Set("X-Fixture-User", user)
			req.Header.Set("Idempotency-Key", key)
			return req
		}
		execute := func(req *http.Request) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			server.ServeHTTP(w, req)
			return w
		}
		const filename = "对账发布.MD"
		raw := []byte("\xef\xbb\xbf# 现行对账流程\r\n\r\n- 核验交接记录。\r\n")
		fileKey := uuid.NewString()
		first := execute(build(a, filename, metadata, fileKey, raw))
		require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
		require.NotContains(t, first.Body.String(), "source_sha256")
		require.NotContains(t, first.Body.String(), "native_id")
		var uploaded struct{ Data bankQueueRow }
		require.NoError(t, json.Unmarshal(first.Body.Bytes(), &uploaded))
		require.Equal(t, filename, uploaded.Data.SourceName)
		require.Equal(t, "markdown", uploaded.Data.SourceKind)
		require.Equal(t, "# 现行对账流程\n\n- 核验交接记录。", uploaded.Data.Content)
		require.Equal(t, bankpublication.Draft, uploaded.Data.Status)
		require.False(t, uploaded.Data.Active)
		require.NotContains(t, get(reviewer).Body.String(), filename)
		require.Equal(t, http.StatusOK, execute(build(a, filename, metadata, fileKey, raw)).Code)
		require.Equal(t, http.StatusConflict, execute(build(a, filename, metadata, fileKey, []byte(uploaded.Data.Content))).Code)
		require.Equal(t, http.StatusUnsupportedMediaType, execute(build(a, "memo.pdf", metadata, uuid.NewString(), raw)).Code)
		require.Equal(t, http.StatusBadRequest, execute(build(a, "memo.txt", metadata, uuid.NewString(), []byte("\xe4\xb8"))).Code)
		require.Equal(t, http.StatusRequestEntityTooLarge, execute(build(a, "memo.txt", metadata, uuid.NewString(), bytes.Repeat([]byte("x"), bankpublication.MaxTextFileBytes+1))).Code)
		require.Equal(t, http.StatusBadRequest, execute(build(a, "memo.txt", strings.TrimSuffix(metadata, "}")+`,"content":"wrong source"}`, uuid.NewString(), raw)).Code)
		filePath := fmt.Sprintf("/%s/versions/%d/", uploaded.Data.RecordID, uploaded.Data.Number)
		require.Equal(t, http.StatusOK, post(a, filePath+"submit", `{"expected_revision":1}`, "").Code)
		require.Contains(t, get(reviewer).Body.String(), filename)
		require.Equal(t, http.StatusAccepted, post(reviewer, filePath+"approve", `{"expected_revision":2}`, "").Code)
		require.Equal(t, 3, native.dispatched)

		// In both cases only ordinary scoped identities are used. The
		// cancelled grant simulates a role change while a user is uploading.
		denied := build(reviewer, "memo.txt", metadata, uuid.NewString(), []byte("short sample"))
		read := false
		denied.Body = observedUploadBody{denied.Body, func() { read = true }}
		require.Equal(t, http.StatusForbidden, execute(denied).Code)
		require.False(t, read, "read an unauthorized HTTP body")
		var count int64
		require.NoError(t, db.Table("bank_publication_versions").Count(&count).Error)
		revoke := build(a, "memo.txt", metadata, uuid.NewString(), []byte("short sample"))
		revoke.Body = observedUploadBody{revoke.Body, func() { authorGranted = false }}
		require.Equal(t, http.StatusForbidden, execute(revoke).Code)
		var after int64
		require.NoError(t, db.Table("bank_publication_versions").Count(&after).Error)
		require.Equal(t, count, after)
		require.Equal(t, 3, native.dispatched)
	})
}
