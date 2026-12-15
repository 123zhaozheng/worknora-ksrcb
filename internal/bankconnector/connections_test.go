package bankconnector

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestConnectionCoversSeveralPersonalLibraries(t *testing.T) {
	for _, pg := range []bool{false, true} {
		name := "SQLite"
		if pg {
			name = "PostgreSQL"
		}
		t.Run(name, func(t *testing.T) {
			s, o, kb, other := fixture(t, pg)
			db := s.db
			web := actor(o)
			second, foreign := uuid.NewString(), uuid.NewString()
			require.NoError(t, db.Exec("INSERT INTO knowledge_bases(id,tenant_id,creator_id,name,type,is_temporary,embedding_model_id,deleted_at) VALUES(?,1,?,'第二个库','document',FALSE,'',NULL)", second, o.user).Error)
			require.NoError(t, db.Exec("INSERT INTO knowledge_bases(id,tenant_id,creator_id,name,type,is_temporary,embedding_model_id,deleted_at) VALUES(?,2,?,'别人的库','document',FALSE,'',NULL)", foreign, other).Error)
			add := func(lib, body string) string {
				r := types.Knowledge{TenantID: 1, KnowledgeBaseID: lib, Type: "file", Title: body, Source: "file", Channel: "web", ParseStatus: "completed", EnableStatus: "enabled"}
				require.NoError(t, db.Create(&r).Error)
				require.NoError(t, db.Exec("INSERT INTO chunks VALUES(?,1,?,?,TRUE,'ready','text',0,?,NULL)", uuid.NewString(), lib, r.ID, body).Error)
				return r.ID
			}
			add(kb, "共同关键词-第一库")
			deep := add(second, "共同关键词-第二库")

			read := []string{"list_documents", "grep_chunks", "read_document", "add_document"}
			var e error
			for _, bad := range [][]string{{kb, foreign}, {kb, kb}, {}, {"not-a-uuid"}} {
				_, _, e = s.connect(web, o, "坏请求", bad, read)
				require.Error(t, e)
			}
			_, _, e = s.connect(bare(), o, "无浏览器", []string{kb}, read)
			require.Error(t, e)

			r, token, e := s.connect(web, o, "多库应用", []string{kb, second}, read)
			require.NoError(t, e)
			require.Len(t, r.Libraries, 2)
			b := binding{credential: credential{r.ID, hash(token)}, secret: token}

			got, e := s.callConnection(bare(), b, "list_knowledge_bases", args{})
			require.NoError(t, e)
			require.Len(t, got, 2)
			got, e = s.callConnection(bare(), b, "grep_chunks", args{Query: "共同关键词"})
			require.NoError(t, e)
			require.Len(t, got, 2)
			got, e = s.callConnection(bare(), b, "grep_chunks", args{Query: "共同关键词", KB: second})
			require.NoError(t, e)
			require.Len(t, got, 1)
			require.Contains(t, fmt.Sprint(got), "第二库")
			got, e = s.callConnection(bare(), b, "read_document", args{ID: deep})
			require.NoError(t, e)
			require.Contains(t, fmt.Sprint(got), second)
			_, e = s.callConnection(bare(), b, "grep_chunks", args{Query: "x", KB: foreign})
			require.ErrorIs(t, e, denied)
			_, e = s.callConnection(bare(), b, "add_document", args{Title: "草稿", Content: "内容"})
			require.ErrorIs(t, e, invalid)
			got, e = s.callConnection(bare(), b, "add_document", args{Title: "草稿", Content: "内容", KB: kb})
			require.NoError(t, e)
			require.Contains(t, fmt.Sprint(got), kb)
			_, e = s.callConnection(bare(), b, "delete_document", args{ID: uuid.NewString(), Revision: 1})
			require.ErrorIs(t, e, denied)
			// A wrong token cannot use the connection.
			_, e = s.callConnection(bare(), binding{credential: credential{r.ID, hash(token + "x")}, secret: token + "x"}, "list_knowledge_bases", args{})
			require.ErrorIs(t, e, denied)

			// A library that is later deleted drops out of the connection.
			require.NoError(t, db.Exec("UPDATE knowledge_bases SET deleted_at=CURRENT_TIMESTAMP WHERE id=?", second).Error)
			got, e = s.callConnection(bare(), b, "list_knowledge_bases", args{})
			require.NoError(t, e)
			require.Len(t, got, 1)
			_, e = s.callConnection(bare(), b, "read_document", args{ID: deep})
			require.ErrorIs(t, e, denied)

			list, e := s.connections(web, o)
			require.NoError(t, e)
			require.Len(t, list, 1)
			require.Len(t, list[0].Libraries, 2)

			require.NoError(t, s.disconnect(web, o, r.ID))
			_, e = s.callConnection(bare(), b, "list_knowledge_bases", args{})
			require.ErrorIs(t, e, denied)
			var live int64
			require.NoError(t, db.Model(&grant{}).Where("connection_id=? AND revoked_at IS NULL", r.ID).Count(&live).Error)
			require.Zero(t, live)
			require.Error(t, s.disconnect(web, o, r.ID))
		})
	}
}

func TestLibrariesEmptyReturnsJSONArray(t *testing.T) {
	s, _, _, _ := fixture(t, false)
	newcomer := owner{tenant: 1, user: uuid.NewString()}
	require.NoError(t, s.db.Exec("INSERT INTO users(id,tenant_id,is_active,deleted_at) VALUES(?,1,TRUE,NULL)", newcomer.user).Error)
	require.NoError(t, s.db.Exec("INSERT INTO tenant_members VALUES(?,1,'active','contributor',NULL)", newcomer.user).Error)

	router := gin.New()
	api := router.Group("/api/v1")
	api.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(actor(newcomer))
		c.Next()
	})
	s.RegisterManagement(api)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/bank/connector-grants/libraries", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"success":true,"data":[]}`, response.Body.String())
}

func bare() context.Context { return context.Background() }

// actor is a verified interactive Web session of the owner.
func actor(o owner) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: o.tenant, UserID: o.user, Role: types.TenantRoleContributor})
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: o.user})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}
