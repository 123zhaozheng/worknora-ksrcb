package bankspace

import (
	"context"
	"math"
	"strconv"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestBankRetrievalPolicy(t *testing.T) {
	fixture, admin, _ := newModelCheckFixture(t)
	ctx := context.Background()
	initial, err := fixture.svc.retrievalSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, retrievalPolicy{Mode: "hybrid", Recall: 10, Rerank: true, TopK: 10, Threshold: 0.2}, initial)
	update := retrievalPolicy{Mode: "keyword", Recall: 28, Rerank: false, TopK: 3, Threshold: 0}
	_, err = fixture.svc.updateRetrieval(ctx, fixture.user("employee", false), update)
	require.ErrorIs(t, err, ErrForbidden)
	saved, err := fixture.svc.updateRetrieval(ctx, admin, update)
	require.NoError(t, err)
	require.Equal(t, 1, saved.Revision)
	_, err = fixture.svc.updateRetrieval(ctx, admin, initial)
	require.ErrorIs(t, err, ErrConflict)
	current, err := fixture.svc.retrievalSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, saved, current)
	var events []types.AuditLog
	require.NoError(t, fixture.db.Find(&events).Error)
	require.Len(t, events, 1)
	require.Equal(t, types.AuditAction("bank.retrieval.update"), events[0].Action)
	require.Contains(t, string(events[0].Details), `"rerank":false`)
	fixture.svc.search = nil
	initial.Revision = current.Revision
	_, err = fixture.svc.updateRetrieval(ctx, admin, initial)
	require.ErrorIs(t, err, ErrUnavailable)
	after, err := fixture.svc.retrievalSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, saved, after)
}

func TestBankRetrievalRequest(t *testing.T) {
	settings := retrievalPolicy{Mode: "hybrid", Recall: 40, Rerank: true, TopK: 2, Threshold: 0}
	for _, mode := range []string{"hybrid", "keyword", "vector"} {
		settings.Mode = mode
		require.NoError(t, settings.validate())
		params := settings.params("问题", []string{"allowed"}, "vector", "bank-rank")
		require.Equal(t, 40, params.MatchCount)
		require.Equal(t, 2, params.Rerank.TopK)
		require.Zero(t, *params.Rerank.Threshold)
		require.True(t, params.Rerank.IsEnabled())
		require.Equal(t, "bank-rank", params.Rerank.ModelID)
		require.Equal(t, []string{"allowed"}, params.KnowledgeBaseIDs)
		require.Equal(t, mode == "keyword", params.DisableVectorMatch)
		require.Equal(t, mode == "vector", params.DisableKeywordsMatch)
	}
	settings.Rerank = false
	params := settings.params("问题", nil, "vector", "bank-rank")
	require.False(t, params.Rerank.IsEnabled())
	require.Empty(t, params.Rerank.ModelID)
	require.Equal(t, 2, params.MatchCount)
	for _, change := range []func(*retrievalPolicy){
		func(input *retrievalPolicy) { input.Mode = "unknown" },
		func(input *retrievalPolicy) { input.Recall = 9 },
		func(input *retrievalPolicy) { input.Recall = 101 },
		func(input *retrievalPolicy) { input.TopK = 0 },
		func(input *retrievalPolicy) { input.TopK = 11 },
		func(input *retrievalPolicy) { input.Threshold = -0.1 },
		func(input *retrievalPolicy) { input.Threshold = 1.1 },
		func(input *retrievalPolicy) { input.Threshold = math.NaN() },
	} {
		input := settings
		change(&input)
		require.ErrorIs(t, input.validate(), ErrInvalid)
	}
}

func TestBankRetrievalCheckOnly(t *testing.T) {
	fixture := newBankClauseFixture()
	first := fixture.hit("first", bankClauseTitle, bankClauseSentence)
	other := fixture.hit("other", bankClauseTitle, bankClauseOther)
	libs := map[string]searchLibrary{"rules": {kbRow: kbRow{ID: "rules", TenantID: 1}, Access: Access{Level: LevelRead}}}
	answer := Answer{Question: bankClauseQuestion}
	collectEvidence(&answer, []*types.SearchResult{first}, nil, fixture.docs, fixture.chunks, libs, other)
	require.Empty(t, answer.Citations)
	require.Len(t, answer.Documents, 1)
	require.Equal(t, first.KnowledgeID, answer.Documents[0].ID)
	many := []*types.SearchResult{first}
	for index := 1; index < 10; index++ {
		many = append(many, fixture.hit(strconv.Itoa(index), bankClauseTitle, bankClauseSentence))
	}
	overflow := Answer{Question: bankClauseQuestion}
	collectEvidence(&overflow, append(many, other), nil, fixture.docs, fixture.chunks, libs)
	require.Empty(t, overflow.Citations)
	require.Len(t, overflow.Documents, 10)
	empty := Answer{Question: bankClauseQuestion}
	collectEvidence(&empty, nil, nil, fixture.docs, fixture.chunks, libs, other)
	require.Empty(t, empty.Citations)
	require.Empty(t, empty.Documents)
	other.ContentRevision--
	current := Answer{Question: bankClauseQuestion}
	collectEvidence(&current, []*types.SearchResult{first}, nil, fixture.docs, fixture.chunks, libs, other)
	require.Len(t, current.Citations, 1)
}
