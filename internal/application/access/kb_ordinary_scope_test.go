package access

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

type protectedFixture struct{}

func (protectedFixture) IsControlled(_ context.Context, t uint64, k string) (bool, error) {
	return t == 6 && k == "controlled-fixture", nil
}

func TestOrdinaryCatalogFenceSurvivesDetachWithoutCreatingScope(t *testing.T) {
	initial := WithControlledLookup(context.Background(), protectedFixture{})
	for _, clone := range []func(context.Context) context.Context{logger.CloneContext, logger.CloneContextWithoutTrace} {
		c := clone(initial)
		input := []*types.KnowledgeBase{
			{ID: "controlled-fixture", TenantID: 6, Name: "do not include", KnowledgeCount: 812},
			{ID: "ordinary-fixture", TenantID: 6, Name: "include this", KnowledgeCount: 1},
		}
		rows, err := OrdinaryKnowledgeBases(c, input)
		if err != nil || len(rows) != 1 || rows[0].Name != "include this" {
			t.Fatalf("ordinary=%+v: %v", rows, err)
		}
		if HasKBGrant(c, "controlled-fixture", 6, types.OrgRoleViewer) {
			t.Fatal("read exclusion unexpectedly granted authority")
		}
		c = clone(WithControlledLookup(context.Background(), nil))
		if known, err := OrdinaryKnowledgeBases(c, input); err == nil || known != nil {
			t.Fatal("lost or corrupted resolver appeared as an ordinary deployment")
		}
	}
}
