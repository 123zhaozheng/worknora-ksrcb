package bankspace

import (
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
	bankClauseOther    = "第二条 经营贷年化利率为4.20%，最长期限为12个月。"
)

type bankClauseFixture struct {
	docs   map[string]types.Knowledge
	chunks map[string]types.Chunk
	titles []*types.Knowledge
}

func newBankClauseFixture() bankClauseFixture {
	return bankClauseFixture{docs: map[string]types.Knowledge{}, chunks: map[string]types.Chunk{}}
}

func (fixture bankClauseFixture) hit(id, title, content string) *types.SearchResult {
	doc := types.Knowledge{ID: id, TenantID: 1, KnowledgeBaseID: "rules", Title: title}
	doc.DocumentRevision = 9
	chunk := types.Chunk{ID: id + "-chunk", KnowledgeID: id, TenantID: doc.TenantID, KnowledgeBaseID: doc.KnowledgeBaseID,
		ChunkIndex: 2, StartAt: 37, ContentRevision: 5, Content: content}
	fixture.docs[id], fixture.chunks[chunk.ID] = doc, chunk
	return &types.SearchResult{ID: chunk.ID, KnowledgeID: id, KnowledgeBaseID: doc.KnowledgeBaseID,
		KnowledgeTitle: title, Content: content, ContentRevision: chunk.ContentRevision}
}

func (fixture bankClauseFixture) replay(scope, question string, level Level, hits ...*types.SearchResult) Answer {
	libs := map[string]searchLibrary{}
	if level != LevelNone {
		libs["rules"] = searchLibrary{kbRow: kbRow{ID: "rules", TenantID: 1}, Access: Access{Level: level}}
	}
	answer := Answer{Question: question, Scope: scope}
	collectEvidence(&answer, hits, fixture.titles, fixture.docs, fixture.chunks, libs)
	answer.resolveOutcome()
	return answer
}

func requireBankClause(t *testing.T, answer Answer, chunk types.Chunk, prefix, sentence string) {
	t.Helper()
	require.Equal(t, "answer", answer.Outcome)
	require.Len(t, answer.Citations, 1)
	start := chunk.StartAt + utf8.RuneCountInString(prefix)
	citation := answer.Citations[0]
	require.Equal(t, Citation{
		DocumentID: chunk.KnowledgeID, ChunkID: chunk.ID, ChunkIndex: chunk.ChunkIndex, Revision: chunk.ContentRevision,
		Start: start, End: start + utf8.RuneCountInString(sentence), Sentence: sentence,
	}, citation)
	require.Equal(t, sentence, string([]rune(chunk.Content)[citation.Start-chunk.StartAt:citation.End-chunk.StartAt]))
}

func TestBankClauseDocumentScope(t *testing.T) {
	const lead = "第一条 本制度适用于本行。还款按月办理。\r\n  "
	for _, example := range []struct{ name, scope, title, prefix string }{
		{"title_with_extension", "all", bankClauseTitle, lead},
		{"first_line", SpacePersonal, "归档材料.txt", "羊仔流程测试制度\r\n" + lead},
	} {
		t.Run(example.name, func(t *testing.T) {
			fixture := newBankClauseFixture()
			other := fixture.hit("other", "青禾流程测试制度.txt", "第一条 另见羊仔流程测试制度。\n"+bankClauseOther)
			target := fixture.hit("target", example.title, example.prefix+bankClauseSentence+"\r\n第三条 按月还款。")
			answer := fixture.replay(example.scope, bankClauseQuestion, LevelRead, other, target)
			requireBankClause(t, answer, fixture.chunks[target.ID], example.prefix, bankClauseSentence)
			require.Equal(t, []AnswerPart{{"annual_rate", []int{0}}, {"max_term", []int{0}}}, answer.Parts)
			require.Len(t, answer.Documents, 1)
			require.Equal(t, target.KnowledgeID, answer.Documents[0].ID)
			require.Equal(t, 9, answer.Documents[0].Revision)
			require.True(t, answer.Documents[0].Readable)
		})
	}
}

func TestBankClauseShortQuestion(t *testing.T) {
	fixture := newBankClauseFixture()
	target := fixture.hit("target", bankClauseTitle, bankClauseSentence)
	answer := fixture.replay(SpacePersonal, "经营贷年化利率是多少？", LevelRead, target)
	requireBankClause(t, answer, fixture.chunks[target.ID], "", bankClauseSentence)
}

func TestBankClauseMissingTerm(t *testing.T) {
	const rate = "经营贷年化利率为3.85%。"
	fixture := newBankClauseFixture()
	target := fixture.hit("target", bankClauseTitle, rate)
	other := fixture.hit("other", "新羊仔流程测试制度.txt", "经营贷最长期限为12个月。")
	answer := fixture.replay("all", bankClauseQuestion, LevelRead, target, other)
	requireBankClause(t, answer, fixture.chunks[target.ID], "", rate)
	require.Equal(t, []AnswerPart{{"annual_rate", []int{0}}, {"max_term", []int{}}}, answer.Parts)
}

func TestBankClauseConflict(t *testing.T) {
	for _, example := range []struct{ name, question, otherTitle string }{
		{"same_title", bankClauseQuestion, bankClauseTitle},
		{"unqualified_product", "经营贷年化利率是多少，最长期限多久？", "青禾流程测试制度.txt"},
	} {
		t.Run(example.name, func(t *testing.T) {
			fixture := newBankClauseFixture()
			first := fixture.hit("first", bankClauseTitle, bankClauseSentence)
			second := fixture.hit("second", example.otherTitle, "第二条 经营贷年化利率为4.20%，最长期限为36个月。")
			answer := fixture.replay("all", example.question, LevelRead, first, second)
			require.Equal(t, "related", answer.Outcome)
			require.Len(t, answer.Documents, 2)
			require.Empty(t, answer.Citations)
			require.Equal(t, []AnswerPart{{"annual_rate", []int{}}, {"max_term", []int{}}}, answer.Parts)
		})
	}
}

func TestBankClauseUnsupported(t *testing.T) {
	for _, example := range []struct{ name, question, content string }{
		{"negation", bankClauseQuestion, "第二条 经营贷年化利率不是3.85%，最长期限为36个月。"},
		{"obsolete", bankClauseQuestion, "第二条 经营贷年化利率为3.85%，最长期限为36个月，仅适用于旧版。"},
		{"version_prefix", "羊仔流程测试制度里经营贷V2.1年化利率是多少？", "第二条 经营贷V2.10年化利率为3.85%。"},
		{"other_product", bankClauseQuestion, "第二条 小微经营贷年化利率为3.85%，最长期限为36个月。"},
		{"inline_reference", bankClauseQuestion, "具体条款见下文。" + bankClauseSentence},
	} {
		t.Run(example.name, func(t *testing.T) {
			fixture := newBankClauseFixture()
			hit := fixture.hit("target", bankClauseTitle, example.content)
			answer := fixture.replay("all", example.question, LevelRead, hit)
			require.Len(t, answer.Retrieved, 1)
			require.Empty(t, answer.Citations)
			for _, part := range answer.Parts {
				require.Empty(t, part.Citations)
			}
		})
	}
}

func TestBankClauseSearchOnly(t *testing.T) {
	fixture := newBankClauseFixture()
	target := fixture.hit("target", bankClauseTitle, bankClauseSentence)
	answer := fixture.replay("all", bankClauseQuestion, LevelSearchOnly, target)
	requireBankClause(t, answer, fixture.chunks[target.ID], "", bankClauseSentence)
	require.Len(t, answer.Documents, 1)
	require.False(t, answer.Documents[0].Readable)
	require.Equal(t, []AnswerPart{{"annual_rate", []int{0}}, {"max_term", []int{0}}}, answer.Parts)

	const rate = "第二条 经营贷年化利率为3.85%。"
	split := fixture.hit("split", bankClauseTitle, rate+"\n第三条 经营贷最长期限为36个月。")
	answer = fixture.replay("all", bankClauseQuestion, LevelRead, split)
	require.Len(t, answer.Citations, 2)
	answer = fixture.replay("all", bankClauseQuestion, LevelSearchOnly, split)
	requireBankClause(t, answer, fixture.chunks[split.ID], "", rate)
	require.Equal(t, []AnswerPart{{"annual_rate", []int{0}}, {"max_term", []int{}}}, answer.Parts)
}

func TestBankClauseSearchOnlyLimits(t *testing.T) {
	fixture := newBankClauseFixture()
	padding := strings.Repeat(" ", 100-utf8.RuneCountInString(bankClauseSentence))
	atLimit := strings.Replace(bankClauseSentence, " ", " "+padding, 1)
	short := fixture.hit("limit", bankClauseTitle, atLimit)
	answer := fixture.replay("all", bankClauseQuestion, LevelSearchOnly, short)
	requireBankClause(t, answer, fixture.chunks[short.ID], "", atLimit)

	long := strings.Replace(atLimit, " ", "  ", 1)
	hit := fixture.hit("long", bankClauseTitle, long)
	answer = fixture.replay("all", bankClauseQuestion, LevelRead, hit)
	requireBankClause(t, answer, fixture.chunks[hit.ID], "", long)
	answer = fixture.replay("all", bankClauseQuestion, LevelSearchOnly, hit)
	require.Equal(t, "related", answer.Outcome)
	require.Empty(t, answer.Citations)

	truncated := fixture.hit("cut", bankClauseTitle, bankClauseSentence)
	truncated.Content = strings.TrimSuffix(bankClauseSentence, "36个月。")
	answer = fixture.replay("all", bankClauseQuestion, LevelSearchOnly, truncated)
	require.Equal(t, "related", answer.Outcome)
	require.Empty(t, answer.Citations)
}

func TestBankClauseSourceRecheck(t *testing.T) {
	fixture := newBankClauseFixture()
	target := fixture.hit("target", bankClauseTitle, bankClauseSentence)
	stale := *target
	stale.ContentRevision--
	answer := fixture.replay("all", bankClauseQuestion, LevelRead, &stale)
	require.Equal(t, "none", answer.Outcome)
	require.Empty(t, answer.Retrieved)
	require.Empty(t, answer.Documents)
	require.Empty(t, answer.Citations)

	doc := fixture.docs[target.KnowledgeID]
	fixture.titles = []*types.Knowledge{&doc}
	answer = fixture.replay("all", bankClauseQuestion, LevelNone, target)
	require.Equal(t, "none", answer.Outcome)
	require.Empty(t, answer.Retrieved)
	require.Empty(t, answer.Documents)
	require.Empty(t, answer.Citations)
}
