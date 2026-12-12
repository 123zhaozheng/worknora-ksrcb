package bankconnector

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type auditRecord struct {
	ID, Action, GrantID, UserID, AppName, KBID, ConnectionID string
}

func requestEvents(t *testing.T, db *gorm.DB, requestID string) []auditRecord {
	t.Helper()
	require.True(t, canonical(requestID))
	var rows []auditRecord
	require.NoError(t, db.Raw(`SELECT e.id, e.action, e.grant_id, COALESCE(g.user_id,p.user_id) AS user_id,
		COALESCE(g.app_name,p.app_name) AS app_name, g.kb_id, COALESCE(g.connection_id,p.id) AS connection_id
		FROM bank_connector_events e
		LEFT JOIN bank_connector_grants g ON g.id=e.grant_id
		LEFT JOIN bank_connector_connections p ON p.id=e.grant_id
		WHERE substr(e.id,1,32)=? ORDER BY e.id`, requestID[:32]).Scan(&rows).Error)
	return rows
}

func TestConnectorRequestAudit(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			store, employee, personal, publisher := fixture(t, engine == "postgres")
			db := store.db
			ctx := actor(employee)
			var logs bytes.Buffer
			store = New(db.Session(&gorm.Session{Logger: logger.New(log.New(&logs, "", 0), logger.Config{LogLevel: logger.Info})}))
			router := gin.New()
			router.Use(func(request *gin.Context) {
				request.Set(types.RequestIDContextKey.String(), request.GetHeader("X-Request-ID"))
				request.Next()
				requestID := request.Writer.Header().Get("X-Connector-Request-ID")
				require.Equal(t, requestID, request.GetString(types.RequestIDContextKey.String()))
				require.Equal(t, requestID, request.Request.Context().Value(types.RequestIDContextKey))
			})
			store.RegisterPublic(router, nil)
			foreign := uuid.NewString()
			require.NoError(t, db.Exec(`INSERT INTO knowledge_bases(id,tenant_id,creator_id,name,type,is_temporary)
				VALUES(?,2,?,'共享','document',FALSE)`, foreign, publisher).Error)
			manager := bankspace.Actor{TenantID: 2, UserID: publisher}
			group, err := store.space.CreateGroup(ctx, manager, "合成共享组")
			require.NoError(t, err)
			require.NoError(t, store.space.AddGroupMember(ctx, manager, group.ID, employee.user, "member"))
			_, err = store.space.AddGrant(ctx, manager, foreign,
				bankspace.GrantInput{SubjectType: bankspace.SubjectGroup, SubjectID: group.ID, Level: bankspace.LevelRead})
			require.NoError(t, err)
			const query = "private%_!"
			add := func(tenant uint64, kb, text string, control types.DocumentControl) string {
				t.Helper()
				doc := types.Knowledge{TenantID: tenant, KnowledgeBaseID: kb, Title: "private-title", Type: "file",
					ParseStatus: "completed", EnableStatus: "enabled", DocumentControl: control}
				require.NoError(t, db.Create(&doc).Error)
				require.NoError(t, db.Exec("INSERT INTO chunks VALUES(?,?,?,?,TRUE,'ready','text',0,?,NULL)",
					uuid.NewString(), tenant, kb, doc.ID, text).Error)
				return doc.ID
			}
			own := add(1, personal, query+"-private-body", types.DocumentControl{})
			shared := add(2, foreign, query+"-shared-body", types.DocumentControl{DocumentState: types.DocApproved, ValidThrough: types.Today()})
			decoy := add(1, personal, "privateXYZ!", types.DocumentControl{})
			replaced := add(1, personal, query, types.DocumentControl{DocumentState: types.DocApproved, ReplacedOn: types.Today()})
			future := add(2, foreign, query, types.DocumentControl{DocumentState: types.DocApproved, EffectiveFrom: "2999-01-01"})
			single, token, err := store.issue(ctx, employee, personal, "single", catalog)
			require.NoError(t, err)
			multi, secret, err := store.connect(ctx, employee, "multi", []string{personal, foreign},
				[]string{"grep_chunks", "search_published", "read_published_excerpt", "add_document", "update_document"})
			require.NoError(t, err)
			seen := map[string]bool{}
			check := func(id, bearer, tool string, input any, action string, libraries ...string) string {
				t.Helper()
				body, requestID := connectorRPC(t, router, id, bearer, tool, input)
				require.False(t, seen[requestID])
				seen[requestID] = true
				events := requestEvents(t, db, requestID)
				require.Len(t, events, len(libraries))
				var targets []string
				for _, row := range events {
					require.True(t, canonical(row.ID))
					require.Equal(t, employee.user, row.UserID)
					require.Equal(t, action, row.Action)
					if id == multi.ID {
						require.Equal(t, "multi", row.AppName)
						require.Equal(t, id, row.ConnectionID)
						require.Equal(t, row.KBID == "", row.GrantID == id)
					} else {
						require.Equal(t, "single", row.AppName)
						require.Equal(t, id, row.GrantID)
					}
					targets = append(targets, row.KBID)
				}
				require.ElementsMatch(t, libraries, targets)
				return body
			}
			check(multi.ID, secret, "", nil, "tools/list", "")
			check(multi.ID, secret, "list_knowledge_bases", map[string]string{}, "list_knowledge_bases", personal, foreign)
			search := map[string]string{"query": query}
			body := check(single.ID, token, "grep_chunks", search, "grep_chunks", personal)
			require.Contains(t, body, own)
			require.NotContains(t, body, replaced)
			require.NotContains(t, body, decoy)
			body = check(single.ID, token, "read_document", map[string]string{"document_id": own}, "read_document", personal)
			require.Contains(t, body, "private-body")
			body = check(multi.ID, secret, "search_published", search, "search_published", foreign)
			require.Contains(t, body, shared)
			require.NotContains(t, body, future)
			body = check(multi.ID, secret, "read_published_excerpt", map[string]string{"document_id": shared}, "read_published_excerpt", foreign)
			require.Contains(t, body, "shared-body")
			check(single.ID, token, "read_document", map[string]string{"document_id": replaced}, "failed:read_document", personal)
			check(multi.ID, secret, "grep_chunks", map[string]string{"query": query, "extra": token}, "failed:grep_chunks", "")
			check(multi.ID, secret, "untrusted-private-name", map[string]string{}, "failed:unknown", "")
			create := map[string]string{"title": "private-draft", "content": "private-content"}
			check(multi.ID, secret, "add_document", create, "add_document", personal)
			var draft draftWitness
			require.NoError(t, db.Take(&draft).Error)
			check(multi.ID, secret, "update_document", map[string]any{"document_id": draft.DocumentID, "expected_revision": 2,
				"title": "private-draft", "content": "private-content"}, "failed:update_document", "")
			sharePersonal(t, store, employee, personal, "group")
			check(single.ID, token, "add_document", create, "failed:add_document", personal)
			require.NoError(t, db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=1").Error)
			require.Empty(t, discoveredTools(t, router, multi.ID, secret))
			check(multi.ID, secret, "search_published", search, "failed:search_published", "")
			require.NoError(t, db.Exec("UPDATE tenant_members SET status='active' WHERE tenant_id=1").Error)
			require.Contains(t, discoveredTools(t, router, multi.ID, secret), "search_published")
			require.NoError(t, store.space.RemoveGroupMember(ctx, manager, group.ID, employee.user))
			require.NotContains(t, discoveredTools(t, router, multi.ID, secret), "search_published")
			body = check(multi.ID, secret, "search_published", search, "failed:search_published", "")
			require.NotContains(t, body, shared)
			check(multi.ID, secret, "grep_chunks", search, "grep_chunks", personal)
			require.NoError(t, store.disconnect(ctx, employee, multi.ID))
			for _, bearer := range []string{secret, "bkg_" + strings.Repeat("0", 64)} {
				req := httptest.NewRequest("POST", "/bank-mcp/"+multi.ID, nil)
				req.Header.Set("Authorization", "Bearer "+bearer)
				response := httptest.NewRecorder()
				router.ServeHTTP(response, req)
				require.Equal(t, http.StatusUnauthorized, response.Code)
				rows := requestEvents(t, db, response.Header().Get("X-Connector-Request-ID"))
				if bearer == secret {
					require.Len(t, rows, 1)
					require.Equal(t, "failed:auth", rows[0].Action)
					require.Equal(t, multi.ID, rows[0].GrantID)
				} else {
					require.Empty(t, rows)
				}
			}
			for _, sensitive := range []string{"private", "shared-body", token, secret, hash(token), hash(secret)} {
				require.NotContains(t, logs.String(), sensitive)
			}
		})
	}
}

func TestConnectorMissingSuccessEvent(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			store, employee, first, _ := fixture(t, engine == "postgres")
			db := store.db
			second := uuid.NewString()
			require.NoError(t, db.Exec(`INSERT INTO knowledge_bases(id,tenant_id,creator_id,name,type,is_temporary)
				VALUES(?,1,?,'另一库','document',FALSE)`, second, employee.user).Error)
			conn, secret, err := store.connect(actor(employee), employee, "rollback", []string{first, second}, catalog)
			require.NoError(t, err)
			condition := `NEW.action IN ('add_document','tools/list') OR (NEW.action='grep_chunks'
				AND NEW.grant_id=(SELECT id FROM bank_connector_grants ORDER BY kb_id DESC LIMIT 1))`
			if engine == "postgres" {
				require.NoError(t, db.Exec(`CREATE FUNCTION skip_event() RETURNS trigger LANGUAGE plpgsql AS $$
					BEGIN IF `+condition+` THEN RETURN NULL; END IF; RETURN NEW; END $$;
					CREATE TRIGGER skip_event BEFORE INSERT ON bank_connector_events
					FOR EACH ROW EXECUTE FUNCTION skip_event()`).Error)
			} else {
				require.NoError(t, db.Exec(`CREATE TRIGGER skip_event BEFORE INSERT ON bank_connector_events
					WHEN `+condition+` BEGIN SELECT RAISE(IGNORE); END`).Error)
			}
			router := gin.New()
			store.RegisterPublic(router, nil)
			for _, test := range []struct {
				tool, action string
				input        map[string]string
			}{
				{"add_document", "failed:add_document", map[string]string{"kb_id": first, "title": "回滚", "content": "合成"}},
				{"grep_chunks", "failed:grep_chunks", map[string]string{"query": "合成"}},
				{"", "failed:tools/list", nil},
			} {
				body, requestID := connectorRPC(t, router, conn.ID, secret, test.tool, test.input)
				require.NotContains(t, body, first)
				require.NotContains(t, body, second)
				if test.tool == "" {
					require.NotContains(t, body, "add_document")
				} else {
					require.Contains(t, body, "isError")
				}
				rows := requestEvents(t, db, requestID)
				require.Len(t, rows, 1)
				require.Equal(t, conn.ID, rows[0].GrantID)
				require.Equal(t, test.action, rows[0].Action)
			}
			for _, table := range []string{"knowledges", "bank_connector_drafts"} {
				var count int64
				require.NoError(t, db.Table(table).Count(&count).Error)
				require.Zero(t, count)
			}
		})
	}
}
