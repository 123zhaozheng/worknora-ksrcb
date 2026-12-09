package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

type controlledCopyWorkerIndex struct {
	mark   string
	outage string
	calls  []string
}

func (x *controlledCopyWorkerIndex) IsControlled(_ context.Context, tenant uint64, kb string) (bool, error) {
	x.calls = append(x.calls, kb)
	if tenant != 1 || kb == x.outage {
		return false, errors.New("bank registry unavailable")
	}
	return kb == x.mark, nil
}

func TestBankCopyWorkerUsesPersistentMarkerWithoutHTTPContext(t *testing.T) {
	for _, c := range []struct {
		name, mark, outage string
		allowed            bool
		checks             int
	}{
		{"ordinary reserved target", "", "", true, 2},
		{"controlled source", "src", "", false, 1},
		{"controlled reserved target", "reserved-copy", "", false, 2},
		{"marker unavailable", "", "reserved-copy", false, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := newFakeKBRepo()
			repo.rows["src"] = &types.KnowledgeBase{ID: "src", TenantID: 1, Name: "Synthetic ordinary", EmbeddingModelID: "synthetic"}
			svc := newPR3KBService(repo, &fakeRegistry{}, &fakeOwnership{})
			idx := &controlledCopyWorkerIndex{mark: c.mark, outage: c.outage}
			svc.SetBankCopyControl(idx)
			// The context represents an independent native worker grant, not
			// an HTTP context carrying authority or a user-provided transfer.
			_, got, err := svc.CopyKnowledgeBase(copyTaskTestContext(t, repo, ""), "src", "")
			if (err == nil) != c.allowed || (got != nil) != c.allowed || (repo.rows["reserved-copy"] != nil) != c.allowed || len(idx.calls) != c.checks {
				t.Fatalf("permission=%v target=%v stored=%v checks=%d", err == nil, got != nil, repo.rows["reserved-copy"] != nil, len(idx.calls))
			}
		})
	}
}
