package bankread

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func webFixture() context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 9, UserID: "employee-a", Role: types.TenantRoleViewer})
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "employee-a"})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func httpFixture(reader Reader, scope Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	g := gin.New()
	register(g.Group("/api/v1"), reader, func(c *gin.Context) { c.Next() }, func(c *gin.Context) { c.Next() },
		func(c *gin.Context) (Scope, bool) {
			if c.Param("id") == scope.LibraryID {
				return scope, true
			}
			return Scope{}, false
		},
		func(context.Context) ([]*types.KnowledgeBase, error) {
			return []*types.KnowledgeBase{
				{TenantID: 9, ID: scope.LibraryID, Name: scope.Title, Description: "not a catalog field", KnowledgeCount: 922},
				{TenantID: 50, ID: "different-workspace", Name: "not visible in this workspace"},
				{TenantID: 9, ID: "ordinary", Name: "native only"},
			}, nil
		})
	return g
}

func action(h http.Handler, ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/api/v1/bank/reading"+path, strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec
}

func TestInteractiveNativeBoundaryAndMinimalControlledCatalog(t *testing.T) {
	reader, scope, _, _ := fixture()
	app := httpFixture(reader, scope)
	web := webFixture()
	bound := bankaccess.BindInteractiveRequest(web)
	for _, c := range []context.Context{context.Background(), web, logger.CloneContext(bound), bankaccess.WithoutHumanAccess(bound)} {
		w := action(app, c, http.MethodGet, "/catalog", "")
		if w.Code != 404 || strings.Contains(w.Body.String(), scope.Title) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w := action(app, bound, http.MethodGet, "/catalog", "")
	contents := w.Body.String()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(contents, scope.Title) {
		t.Fatal(w.Code, contents)
	}
	for _, private := range []string{"different-workspace", "922", "not a catalog field", "knowledge_count", "native only"} {
		if strings.Contains(contents, private) {
			t.Fatalf("unexpected raw metadata field %q", private)
		}
	}
	for _, route := range []string{"/wrong-library", "/fixture-kb/sources/protected?version=7&policy=63", "/fixture-kb/sources/visible/download"} {
		if w := action(app, bound, http.MethodGet, route, ""); w.Code != 404 {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body.String())
		}
	}
}

func TestScopedReaderHttpPinsDoNotShowContentOnRevisionOrAuditFailure(t *testing.T) {
	reader, scope, store, authority := fixture()
	app := httpFixture(reader, scope)
	ctx := bankaccess.BindInteractiveRequest(webFixture())
	post := "/fixture-kb/search"
	if w := action(app, ctx, http.MethodPost, post, `{"query":"柜面","other_scope":"forbidden"}`); w.Code != 400 || store.calls != 0 {
		t.Fatal(w.Code, store.calls, w.Body.String())
	}
	w := action(app, ctx, http.MethodPost, post, `{"query":"柜面"}`)
	var out struct{ Data []Hit }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Data) != 1 || out.Data[0].Policy != 63 {
		t.Fatal(w.Code, w.Body.String())
	}
	page := "/fixture-kb/sources/visible/citations/part?version=7&policy=63&chunk_version=2"
	if allowed := action(app, ctx, http.MethodGet, page, ""); allowed.Code != 200 || !strings.Contains(allowed.Body.String(), "派生") &&
		!strings.Contains(allowed.Body.String(), "derived_text") {
		t.Fatal(allowed.Code, allowed.Body.String())
	}
	authority.policy++
	if stale := action(app, ctx, http.MethodGet, page, ""); stale.Code != 409 || strings.Contains(stale.Body.String(), "柜面") {
		t.Fatal(stale.Code, stale.Body.String())
	}
	authority.outage = true
	if unavailable := action(app, ctx, http.MethodPost, post, `{"query":"柜面"}`); unavailable.Code != 503 || strings.Contains(unavailable.Body.String(), "柜面") {
		t.Fatal(unavailable.Code, unavailable.Body.String())
	}
}
