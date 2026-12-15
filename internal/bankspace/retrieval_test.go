package bankspace

import (
	"context"
	"math"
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
		effective := mode
		if mode == "vector" {
			effective = ToolModeSemantic
		}
		group := toolSearchGroup{matchCount: settings.Recall, kbIDs: []string{"allowed"}, documents: []string{"visible"}}
		setup := toolSearchRerankSetup{modelID: "bank-rank", valid: true, threshold: settings.Threshold}
		params := toolSearchSearchParams("问题", effective, group, toolSearchRerankOptions(setup, settings.Rerank, settings.TopK))
		require.Equal(t, []string{"visible"}, params.KnowledgeIDs)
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
	params := toolSearchSearchParams("问题", ToolModeHybrid, toolSearchGroup{matchCount: settings.TopK}, toolSearchRerankOptions(toolSearchRerankSetup{valid: true}, settings.Rerank, settings.TopK))
	require.Nil(t, params.Rerank)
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

func TestBankRetrievalRequiresCitedFacts(t *testing.T) {
	first := b11ClauseSpan("e1", "first", 0, 1, bankClauseSentence, false)
	other := b11ClauseSpan("e2", "other", 1, 1, "第二条 经营贷年化利率为4.20%，最长期限为12个月。", false)
	base := Answer{Question: bankClauseQuestion}
	// A retrieved but uncited passage cannot supply numbers for a claim.
	_, err := groundAgentAnswer(base, b11OneClaimRaw(t, bankClauseSentence, "e2"), []toolSpan{first, other})
	require.Error(t, err)
	snapshots, err := groundAgentAnswer(base, b11OneClaimRaw(t, bankClauseSentence, "e1"), []toolSpan{first, other})
	require.NoError(t, err)
	answer := b11LastAnswer(t, snapshots)
	require.Len(t, answer.Citations, 1)
	require.Equal(t, "first", answer.Citations[0].ChunkID)
}
