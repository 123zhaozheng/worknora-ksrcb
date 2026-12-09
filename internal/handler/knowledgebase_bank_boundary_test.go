package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
)

type nativeCatalogMarker struct{ unavailable bool }

func (m nativeCatalogMarker) IsControlled(_ context.Context, tenant uint64, id string) (bool, error) {
	if m.unavailable {
		return false, errors.New("fixture marker unavailable")
	}
	return tenant == 1 && id == "controlled-synthetic", nil
}

func TestNativeCatalogDoesNotExposeControlledMetadataOrCounts(t *testing.T) {
	rows := []*types.KnowledgeBase{
		{ID: "controlled-synthetic", TenantID: 1, Name: "synthetic protected label", Description: "synthetic private description", KnowledgeCount: 9990011},
		{ID: "ordinary-synthetic", TenantID: 1, Name: "standard fixture label", KnowledgeCount: 3},
	}
	router := newListKBRouter(t, &stubListKBService{kbs: rows}, &stubVectorStoreService{})
	request := func(unavailable bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/knowledge-bases", nil)
		router.ServeHTTP(w, r.WithContext(access.WithControlledLookup(r.Context(), nativeCatalogMarker{unavailable})))
		return w
	}
	for _, scenario := range []struct {
		unavailable bool
		status      int
	}{{false, 200}, {true, 503}} {
		w := request(scenario.unavailable)
		response := w.Body.String()
		if w.Code != scenario.status {
			t.Fatalf("%d: %s", w.Code, response)
		}
		for _, canary := range []string{"controlled-synthetic", "synthetic protected label", "synthetic private description", "9990011"} {
			if strings.Contains(response, canary) {
				t.Fatalf("native response contained %q", canary)
			}
		}
		if !scenario.unavailable && !strings.Contains(response, "standard fixture label") {
			t.Fatal("ordinary row disappeared", response)
		}
	}
}
