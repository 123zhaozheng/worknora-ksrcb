package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type catalogMarkerFixture struct{ outage bool }

func (m catalogMarkerFixture) IsControlled(_ context.Context, tenant uint64, id string) (bool, error) {
	if m.outage {
		return false, errors.New("marker fixture unavailable")
	}
	return tenant == 1 && id == "controlled", nil
}

type catalogKBFixture struct {
	interfaces.KnowledgeBaseService
}

func (catalogKBFixture) ListKnowledgeBases(context.Context) ([]*types.KnowledgeBase, error) {
	return []*types.KnowledgeBase{
		{ID: "controlled", TenantID: 1, Type: types.KnowledgeBaseTypeDocument},
		{ID: "ordinary", TenantID: 1, Type: types.KnowledgeBaseTypeDocument},
	}, nil
}

func TestNativeOrdinaryDocumentSearchLimitsBeforeRepository(t *testing.T) {
	r := &callerScopeSearchRepo{}
	kg := &knowledgeService{kbService: catalogKBFixture{}, repo: r}
	base := newSharedAccessContext()
	ctx := access.WithControlledLookup(base, catalogMarkerFixture{})
	if _, _, _, err := kg.SearchKnowledge(ctx, "workstation", 0, 20, nil); err != nil || len(r.scopes) != 1 || r.scopes[0].KBID != "ordinary" {
		t.Fatalf("count scope=%+v: %v", r.scopes, err)
	}
	r.scopes = nil
	if _, _, _, err := kg.SearchKnowledgeForScopes(ctx, []types.KnowledgeSearchScope{{TenantID: 1, KBID: "controlled"}}, "workstation", 0, 20, nil); err != nil || r.scopes != nil {
		t.Fatalf("empty ordinary query reached repository: scopes=%+v error=%v", r.scopes, err)
	}
	offline := access.WithControlledLookup(base, catalogMarkerFixture{outage: true})
	if _, _, _, err := kg.SearchKnowledge(offline, "workstation", 0, 20, nil); err == nil || r.scopes != nil {
		t.Fatalf("marker outage fell through to query: scopes=%+v error=%v", r.scopes, err)
	}
	if _, _, _, err := kg.SearchKnowledge(base, "workstation", 0, 20, nil); err != nil || len(r.scopes) != 2 {
		t.Fatalf("unconfigured upstream regression: scopes=%+v error=%v", r.scopes, err)
	}
}
