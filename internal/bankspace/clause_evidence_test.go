package bankspace

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

const (
	bankClauseQuestion = "羊仔流程测试制度里经营贷年化利率是多少，最长期限多久？"
	bankClauseTitle    = "羊仔流程测试制度.txt"
	bankClauseSentence = "第二条 经营贷年化利率为3.85%，最长期限为36个月。"
	bankClauseRate     = "第二条 经营贷年化利率为3.85%。"
	bankClauseTerm     = "第三条 经营贷最长期限为36个月。"
)

func b11ClauseSpan(
	id, chunkID string,
	chunkIndex, contentRevision int,
	sentence string,
	restricted bool,
) toolSpan {
	return b11Span(b11SpanSpec{
		ID: id, DocumentID: "target", KBID: "rules", Title: bankClauseTitle,
		ChunkID: chunkID, DocumentRevision: 9, ContentRevision: contentRevision,
		ChunkIndex: chunkIndex, StartAt: 37, Readable: !restricted,
		Restricted: restricted, Sentence: sentence,
	})
}

func TestBankClauseGroundingDocumentScope(t *testing.T) {
	for _, example := range []struct {
		name, scope string
	}{
		{"all", "all"},
		{"personal", SpacePersonal},
	} {
		t.Run(example.name, func(t *testing.T) {
			other := b11Span(b11SpanSpec{
				ID: "e-other", DocumentID: "other", KBID: "rules", Title: "青禾流程测试制度.txt",
				ChunkID: "other-chunk", DocumentRevision: 3, ContentRevision: 1, ChunkIndex: 0,
				StartAt: 9, Readable: true,
				Sentence: "第一条 另见羊仔流程测试制度。\n第二条 经营贷年化利率为4.20%，最长期限为12个月。",
			})
			target := b11ClauseSpan("e1", "target-chunk", 2, 5, bankClauseSentence, false)
			snapshots, err := groundAgentAnswer(
				Answer{Question: bankClauseQuestion, Scope: example.scope},
				b11OneClaimRaw(t, bankClauseSentence, "e1"),
				[]toolSpan{other, target},
			)
			require.NoError(t, err)
			answer := b11LastAnswer(t, snapshots)
			require.Equal(t, example.scope, answer.Scope)
			require.Equal(t, "answer", answer.Outcome)
			require.False(t, answer.Partial)
			require.Equal(t, []AnswerPart{
				{Field: "", Citations: []int{0}},
			}, answer.Parts)
			require.Equal(t, []Citation{{
				DocumentID: "target", ChunkID: "target-chunk", ChunkIndex: 2, Revision: 5,
				Start: 37, End: 37 + utf8.RuneCountInString(bankClauseSentence), Sentence: bankClauseSentence,
			}}, answer.Citations)
			require.Equal(t, []AnswerDocument{{
				ID: "target", KBID: "rules", Title: bankClauseTitle, Library: bankClauseTitle,
				Revision: 9, Readable: true,
			}}, answer.Documents)
		})
	}
}

func TestBankClauseGroundingShortQuestion(t *testing.T) {
	target := b11ClauseSpan("e1", "target-chunk", 2, 5, bankClauseSentence, false)
	snapshots, err := groundAgentAnswer(
		Answer{Question: "经营贷年化利率是多少？", Scope: SpacePersonal},
		b11OneClaimRaw(t, bankClauseSentence, "e1"),
		[]toolSpan{target},
	)
	require.NoError(t, err)
	answer := b11LastAnswer(t, snapshots)
	require.Equal(t, "answer", answer.Outcome)
	require.False(t, answer.Partial)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
	}, answer.Parts)
	require.Equal(t, []Citation{target.Citation}, answer.Citations)
}

func TestBankClauseGroundingMissingTerm(t *testing.T) {
	target := b11ClauseSpan("e1", "target-chunk", 2, 5, bankClauseRate, false)
	raw := b11Raw(t, []b11ModelClaim{
		{Text: bankClauseRate, Evidence: []string{"e1"}},
	}, []string{"最长期限"})
	snapshots, err := groundAgentAnswer(
		Answer{Question: bankClauseQuestion, Scope: "all"},
		raw,
		[]toolSpan{target},
	)
	require.NoError(t, err)
	answer := b11LastAnswer(t, snapshots)
	require.Equal(t, "answer", answer.Outcome)
	require.True(t, answer.Partial)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
		{Field: "最长期限", Citations: []int{}},
	}, answer.Parts)
	require.Equal(t, []Citation{target.Citation}, answer.Citations)
}

func TestBankClauseGroundingConstraints(t *testing.T) {
	for _, example := range []struct {
		name, spanSentence, claim, wantErr string
	}{
		{
			name:         "negation",
			spanSentence: "第二条 经营贷年化利率不是3.85%，最长期限为36个月。",
			claim:        bankClauseSentence,
			wantErr:      "changes a number's negation or qualifier",
		},
		{
			name:         "obsolete scope",
			spanSentence: "第二条 经营贷年化利率为3.85%，最长期限为36个月，仅适用于旧版。",
			claim:        bankClauseSentence,
			wantErr:      "changes a number's negation or qualifier",
		},
		{
			name:         "version mismatch",
			spanSentence: "第二条 经营贷V2.10年化利率为3.85%。",
			claim:        "第二条 经营贷V2.2年化利率为3.85%。",
			wantErr:      "unsupported number or unit",
		},
	} {
		t.Run(example.name, func(t *testing.T) {
			target := b11ClauseSpan("e1", "target-chunk", 2, 5, example.spanSentence, false)
			_, err := groundAgentAnswer(
				Answer{Question: bankClauseQuestion, Scope: "all"},
				b11OneClaimRaw(t, example.claim, "e1"),
				[]toolSpan{target},
			)
			require.ErrorContains(t, err, example.wantErr)
		})
	}

	for _, sentence := range []string{
		"第二条 经营贷年化利率不是3.85%，最长期限为36个月。",
		"第二条 经营贷年化利率为3.85%，最长期限为36个月，仅适用于旧版。",
		"第二条 经营贷V2.10年化利率为3.85%。",
	} {
		t.Run("exact:"+sentence, func(t *testing.T) {
			target := b11ClauseSpan("e1", "target-chunk", 2, 5, sentence, false)
			snapshots, err := groundAgentAnswer(
				Answer{Question: bankClauseQuestion, Scope: "all"},
				b11OneClaimRaw(t, sentence, "e1"),
				[]toolSpan{target},
			)
			require.NoError(t, err)
			require.NotEmpty(t, snapshots)
		})
	}
}

func TestBankClauseGroundingRestrictedSpans(t *testing.T) {
	t.Run("search only keeps document unreadable", func(t *testing.T) {
		target := b11ClauseSpan("e1", "target-chunk", 2, 5, bankClauseSentence, true)
		snapshots, err := groundAgentAnswer(
			Answer{Question: bankClauseQuestion, Scope: "all"},
			b11OneClaimRaw(t, bankClauseSentence, "e1"),
			[]toolSpan{target},
		)
		require.NoError(t, err)
		answer := b11LastAnswer(t, snapshots)
		require.Equal(t, "answer", answer.Outcome)
		require.False(t, answer.Partial)
		require.Equal(t, []Citation{target.Citation}, answer.Citations)
		require.Len(t, answer.Documents, 1)
		require.False(t, answer.Documents[0].Readable)
		require.Equal(t, []AnswerPart{
			{Field: "", Citations: []int{0}},
		}, answer.Parts)
	})

	rateSpan := b11ClauseSpan("e1", "target-1", 1, 5, bankClauseRate, false)
	termSpan := b11ClauseSpan("e2", "target-2", 2, 5, bankClauseTerm, false)
	raw := b11Raw(t, []b11ModelClaim{
		{Text: bankClauseRate, Evidence: []string{"e1"}},
		{Text: bankClauseTerm, Evidence: []string{"e2"}},
	}, nil)

	t.Run("read scope supports two chunks", func(t *testing.T) {
		snapshots, err := groundAgentAnswer(
			Answer{Question: bankClauseQuestion, Scope: "all"},
			raw,
			[]toolSpan{rateSpan, termSpan},
		)
		require.NoError(t, err)
		answer := b11LastAnswer(t, snapshots)
		require.False(t, answer.Partial)
		require.Equal(t, []Citation{rateSpan.Citation, termSpan.Citation}, answer.Citations)
		require.Len(t, answer.Documents, 1)
		require.Equal(t, []AnswerPart{
			{Field: "", Citations: []int{0}},
			{Field: "", Citations: []int{1}},
		}, answer.Parts)
	})

	t.Run("search only rejects a second excerpt window", func(t *testing.T) {
		restrictedRate := rateSpan
		restrictedRate.Restricted = true
		restrictedRate.Source.Readable = false
		restrictedTerm := termSpan
		restrictedTerm.Restricted = true
		restrictedTerm.Source.Readable = false
		_, err := groundAgentAnswer(
			Answer{Question: bankClauseQuestion, Scope: "all"},
			raw,
			[]toolSpan{restrictedRate, restrictedTerm},
		)
		require.ErrorContains(t, err, "more than one excerpt window")
	})

	t.Run("search only limits claims and clips citations to one hundred runes", func(t *testing.T) {
		const question = "经营贷条款是什么？"
		atLimit := strings.Repeat("甲", 100)
		overLimit := strings.Repeat("甲", 101)

		restricted := b11ClauseSpan("e1", "target-limit", 2, 5, atLimit, true)
		snapshots, err := groundAgentAnswer(
			Answer{Question: question, Scope: "all"},
			b11OneClaimRaw(t, atLimit, "e1"),
			[]toolSpan{restricted},
		)
		require.NoError(t, err)
		answer := b11LastAnswer(t, snapshots)
		require.Equal(t, []Citation{{
			DocumentID: "target", ChunkID: "target-limit", ChunkIndex: 2, Revision: 5,
			Start: 37, End: 137, Sentence: atLimit,
		}}, answer.Citations)
		require.False(t, answer.Documents[0].Readable)

		tooLong := b11ClauseSpan("e1", "target-long", 2, 5, overLimit, true)
		snapshots, err = groundAgentAnswer(
			Answer{Question: question, Scope: "all"},
			b11OneClaimRaw(t, overLimit, "e1"),
			[]toolSpan{tooLong},
		)
		require.ErrorContains(t, err, "exceeds the excerpt limit")
		require.Empty(t, snapshots)
		snapshots, err = groundAgentAnswer(
			Answer{Question: question, Scope: "all"},
			b11OneClaimRaw(t, atLimit, "e1"),
			[]toolSpan{tooLong},
		)
		require.NoError(t, err)
		answer = b11LastAnswer(t, snapshots)
		require.Len(t, answer.Citations, 1)
		require.Equal(t, atLimit, answer.Citations[0].Sentence)
		require.Equal(t, 137, answer.Citations[0].End)
		require.False(t, answer.Documents[0].Readable)

		readable := b11ClauseSpan("e1", "target-long", 2, 5, overLimit, false)
		snapshots, err = groundAgentAnswer(
			Answer{Question: question, Scope: "all"},
			b11OneClaimRaw(t, overLimit, "e1"),
			[]toolSpan{readable},
		)
		require.NoError(t, err)
		answer = b11LastAnswer(t, snapshots)
		require.Len(t, answer.Citations, 1)
		require.Equal(t, overLimit, answer.Citations[0].Sentence)
		require.Equal(t, 138, answer.Citations[0].End)
		require.True(t, answer.Documents[0].Readable)

		beyondCut := b11ClauseSpan("e1", "target-cut", 2, 5, atLimit+"利率为3.85%。", true)
		_, err = groundAgentAnswer(
			Answer{Question: question, Scope: "all"},
			b11OneClaimRaw(t, "利率为3.85%。", "e1"),
			[]toolSpan{beyondCut},
		)
		require.ErrorContains(t, err, "unsupported number or unit")
	})
}

func TestBankClauseHistoryRecheck(t *testing.T) {
	fixture, _, _ := newModelCheckFixture(t)
	ctx := context.Background()
	require.NoError(t, fixture.db.AutoMigrate(&answerAudit{}, &types.Chunk{}))
	owner, reader := fixture.user("clause-owner", false), fixture.user("clause-reader", false)
	kbID := fixture.kb(owner, "制度")
	fixture.grant(kbID, owner, SubjectUser, reader.UserID, LevelRead, false, false)

	const sentence = bankClauseRate
	document := types.Knowledge{
		ID: "clause-version-doc", TenantID: owner.TenantID, KnowledgeBaseID: kbID, Title: bankClauseTitle,
		Type: "file", ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled",
		DocumentControl: types.DocumentControl{DocumentRevision: 9}, CustomMetadata: types.JSON("{}"),
	}
	require.NoError(t, fixture.db.Create(&document).Error)
	var stored types.Knowledge
	require.NoError(t, fixture.db.First(&stored, "id = ?", document.ID).Error)
	chunk := types.Chunk{
		ID: "clause-version-chunk", TenantID: owner.TenantID, KnowledgeBaseID: kbID, KnowledgeID: document.ID,
		ChunkIndex: 2, StartAt: 37, EndAt: 37 + utf8.RuneCountInString(sentence), Content: sentence,
		ContentRevision: 5, IsEnabled: true, IndexStatus: "ready", ChunkType: types.ChunkTypeText,
	}
	require.NoError(t, fixture.db.Create(&chunk).Error)

	span := b11Span(b11SpanSpec{
		ID: "e1", DocumentID: document.ID, KBID: kbID, Title: bankClauseTitle,
		ChunkID: chunk.ID, DocumentRevision: stored.DocumentRevision, ContentRevision: chunk.ContentRevision,
		ChunkIndex: chunk.ChunkIndex, StartAt: chunk.StartAt, Readable: true,
		UpdatedAt: stored.UpdatedAt, Sentence: sentence,
	})
	snapshots, err := groundAgentAnswer(
		Answer{
			ID: "clause-history-answer", Question: bankClauseQuestion, Scope: "all",
			Time: fixture.clock.UTC(),
		},
		b11OneClaimRaw(t, sentence, "e1"),
		[]toolSpan{span},
	)
	require.NoError(t, err)
	answer := b11LastAnswer(t, snapshots)
	require.NoError(t, fixture.svc.saveAnswer(ctx, reader, answer))

	history, err := fixture.svc.answerHistory(ctx, reader, answer.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, 9, history[0].Documents[0].Revision)
	require.Equal(t, 5, history[0].Citations[0].Revision)

	require.NoError(t, fixture.db.Model(&types.Chunk{}).Where("id = ?", chunk.ID).Updates(map[string]any{
		"content_revision": chunk.ContentRevision + 1,
		"content":          sentence + "更新",
	}).Error)
	history, err = fixture.svc.answerHistory(ctx, reader, answer.ID)
	require.NoError(t, err)
	require.Empty(t, history)

	require.NoError(t, fixture.db.Model(&types.Chunk{}).Where("id = ?", chunk.ID).Updates(map[string]any{
		"content_revision": chunk.ContentRevision,
		"content":          sentence,
	}).Error)
	require.NoError(t, fixture.db.Table("knowledges").Where("id = ?", document.ID).
		UpdateColumns(map[string]any{
			"document_revision": stored.DocumentRevision + 1,
			"updated_at":        stored.UpdatedAt,
		}).Error)
	history, err = fixture.svc.answerHistory(ctx, reader, answer.ID)
	require.NoError(t, err)
	require.Empty(t, history)

	require.NoError(t, fixture.db.Table("knowledges").Where("id = ?", document.ID).
		UpdateColumns(map[string]any{
			"document_revision": stored.DocumentRevision,
			"updated_at":        stored.UpdatedAt,
		}).Error)
	history, err = fixture.svc.answerHistory(ctx, reader, answer.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)

	require.NoError(t, fixture.db.Where("kb_id = ? AND subject_id = ?", kbID, reader.UserID).
		Delete(&grantRow{}).Error)
	history, err = fixture.svc.answerHistory(ctx, reader, answer.ID)
	require.NoError(t, err)
	require.Empty(t, history)
}
