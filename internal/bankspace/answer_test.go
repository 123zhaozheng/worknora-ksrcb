package bankspace

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestBankAnswerOutcomes(t *testing.T) {
	for _, example := range []struct {
		rerank                   types.RerankOutcome
		partial, related, quoted bool
		outcome                  string
		degraded                 bool
	}{
		{types.RerankOutcomeNoModel, false, false, false, "none", false},
		{types.RerankOutcomeNoModel, false, true, true, "answer", false},
		{types.RerankOutcomeNoCandidates, false, false, false, "none", false},
		{types.RerankOutcomeOK, true, true, true, "answer", false},
		{types.RerankOutcomeOK, true, true, false, "related", false},
		{types.RerankOutcomeModelUnavailable, false, false, false, "unavailable", true},
		{types.RerankOutcomeModelError, false, false, false, "unavailable", true},
		{types.RerankOutcomeModelError, false, true, true, "answer", true},
		{types.RerankOutcomeModelError, true, true, false, "related", true},
		{types.RerankOutcomeThresholdDegraded, false, true, true, "answer", true},
		{"", true, false, false, "unavailable", false},
	} {
		answer := Answer{Partial: example.partial}
		if example.related {
			answer.Documents = []AnswerDocument{{ID: "doc"}}
		}
		if example.quoted {
			answer.Citations = []Citation{{DocumentID: "doc"}}
		}
		answer.recordRerank(example.rerank)
		answer.resolveOutcome()
		require.Equal(t, example.rerank, answer.RerankOutcome)
		require.Equal(t, example.degraded, answer.Degraded)
		require.Equal(t, example.outcome, answer.Outcome)
		require.Equal(t, example.partial, answer.Partial)
	}
	for _, outcomes := range [][]types.RerankOutcome{
		{types.RerankOutcomeNoModel, types.RerankOutcomeModelError, types.RerankOutcomeOK},
		{types.RerankOutcomeModelError, types.RerankOutcomeNoCandidates, types.RerankOutcomeNoModel},
	} {
		var answer Answer
		for _, outcome := range outcomes {
			answer.recordRerank(outcome)
		}
		require.Equal(t, types.RerankOutcomeModelError, answer.RerankOutcome)
		require.True(t, answer.Degraded)
	}
}

func TestBankAnswerEvidenceSelection(t *testing.T) {
	const rate = "青禾经营贷年化利率为3.1%。"
	const term = "青禾经营贷最长期限为三年。"
	const other = "云桥周转贷年化利率为4.2%。"
	const question = "青禾经营贷的年化利率和最长期限分别是多少？"
	const prefix = "# " + rate + "\r\n  资料摘要。  "
	docs := map[string]types.Knowledge{}
	chunks := map[string]types.Chunk{}
	libs := map[string]searchLibrary{
		"visible": {kbRow: kbRow{ID: "visible", TenantID: 1}, Access: Access{Level: LevelRead}},
	}
	hit := func(id, doc, library, content string) *types.SearchResult {
		docs[doc] = types.Knowledge{ID: doc, TenantID: 1, KnowledgeBaseID: library}
		chunks[id] = types.Chunk{ID: id, TenantID: 1, KnowledgeBaseID: library, KnowledgeID: doc,
			ChunkIndex: len(chunks), StartAt: 17, Content: content, ContentRevision: 7}
		return &types.SearchResult{ID: id, KnowledgeBaseID: library, KnowledgeID: doc, Content: content, ContentRevision: 7}
	}
	replay := func(query string, hits ...*types.SearchResult) (Answer, evidenceCounts) {
		t.Helper()
		answer := Answer{Question: query}
		stats := collectEvidence(&answer, hits, nil, docs, chunks, libs)
		answer.resolveOutcome()
		for _, citation := range answer.Citations {
			chunk := chunks[citation.ChunkID]
			require.Equal(t, chunk.KnowledgeID, citation.DocumentID)
			require.Equal(t, chunk.ContentRevision, citation.Revision)
			require.Equal(t, chunk.ChunkIndex, citation.ChunkIndex)
			require.Equal(t, citation.Sentence, string([]rune(chunk.Content)[citation.Start-chunk.StartAt:citation.End-chunk.StartAt]))
		}
		t.Logf("recalled=%d verified=%d related=%d quotable=%d located=%d cited=%d",
			stats.recalled, stats.verified, stats.related, stats.quotable, stats.located, len(answer.Citations))
		return answer, stats
	}
	first := hit("rate", "first", "visible", prefix+rate)
	second := hit("term", "first", "visible", term)
	third := hit("other", "second", "visible", other)
	hidden := hit("hidden", "private", "revoked", rate)
	stale := hit("stale", "replaced", "visible", term)
	stale.ContentRevision--
	truncated := hit("cut", "short", "visible", rate)
	truncated.Content = "青禾经营贷"
	unrelated := hit("unrelated", "else", "visible", "请按日期登记。")
	answer, stats := replay(question, hidden, stale, unrelated, truncated, second, first)
	require.Equal(t, evidenceCounts{6, 4, 3, 3, 2}, stats)
	require.Len(t, answer.Retrieved, 3)
	require.Len(t, answer.Documents, 2)
	require.Len(t, answer.Citations, 2)
	require.Equal(t, 17+utf8.RuneCountInString(prefix), answer.Citations[0].Start)
	require.Equal(t, rate, answer.Citations[0].Sentence)
	require.Equal(t, term, answer.Citations[1].Sentence)
	require.Equal(t, []AnswerPart{{"annual_rate", []int{0}}, {"max_term", []int{1}}}, answer.Parts)
	answer, _ = replay("青禾经营贷和云桥周转贷的年化利率分别是多少？", third, first)
	require.Len(t, answer.Citations, 2)
	require.Equal(t, "first", answer.Citations[0].DocumentID)
	require.Equal(t, "second", answer.Citations[1].DocumentID)
	answer, _ = replay("青禾经营贷利率是多少，云桥周转贷最长期限呢？", first, second, third)
	require.Len(t, answer.Citations, 1)
	require.Len(t, answer.Parts, 2)
	require.Empty(t, answer.Parts[1].Citations)
	require.False(t, answer.Partial)
	answer, _ = replay(question, hidden, stale)
	require.Equal(t, "none", answer.Outcome)
	require.Empty(t, answer.Retrieved)
	require.Empty(t, answer.Documents)
	require.Empty(t, answer.Citations)
	conflict := hit("conflict", "different", "visible", "青禾经营贷年化利率为4.9%。")
	answer, _ = replay("青禾经营贷年化利率是多少？", first, conflict)
	require.Equal(t, "related", answer.Outcome)
	require.Empty(t, answer.Citations)
	full := hit("full", "full", "visible", "青禾经营贷年化利率为3.1%，最长期限为三年。")
	answer, _ = replay(question, full)
	require.Len(t, answer.Citations, 1)
	require.Equal(t, []AnswerPart{{"annual_rate", []int{0}}, {"max_term", []int{0}}}, answer.Parts)
	answer, _ = replay("关于青禾经营贷，年化利率和最长期限分别是多少？", full)
	require.Equal(t, []AnswerPart{{"annual_rate", []int{0}}, {"max_term", []int{0}}}, answer.Parts)
	answer, _ = replay(question, full, conflict)
	require.Empty(t, answer.Citations)
	require.Equal(t, "related", answer.Outcome)
	answer, _ = replay("青禾经营贷，年化利率是多少？", second)
	require.Empty(t, answer.Citations)
	answer, _ = replay("2025年，青禾经营贷年化利率是多少？", first)
	require.Empty(t, answer.Citations)
	answer, _ = replay("渠道服务V3.0与报表服务V2.1分别什么时候上线？",
		hit("launch2", "release2", "visible", "报表服务V2.1于2026年5月2日上线。"),
		hit("launch1", "release1", "visible", "渠道服务V3.0于2026年3月1日正式上线。"))
	require.Len(t, answer.Citations, 2)
	require.Equal(t, "release1", answer.Citations[0].DocumentID)
	require.Equal(t, "release2", answer.Citations[1].DocumentID)
	const release = "服务平台V3.0于2026年3月1日面向全员上线。"
	const counts = "截至2026年3月5日，平台已上线6项服务、4个专区。"
	const questionCounts = "服务平台V3.0什么时候面向全员上线，上线了多少项服务和专区？"
	answer, _ = replay(questionCounts, hit("notice", "info", "visible", release+counts))
	require.Len(t, answer.Citations, 2)
	answer, _ = replay(questionCounts, hit("notice", "info", "visible", release+"\r\n"+counts))
	require.Len(t, answer.Citations, 2)
	answer, _ = replay(questionCounts, hit("wrong", "info", "visible", release+"另一个平台已上线6项服务、4个专区。"))
	require.Len(t, answer.Citations, 1)
	answer, _ = replay("服务平台V3.0和报表平台分别如何安排复核与分工？", hit("notice", "info", "visible", release+counts))
	require.Equal(t, "related", answer.Outcome)
	answer, _ = replay("业务项目申报材料的牵头单位是谁，子任务分别是什么？",
		hit("form", "info", "visible", "业务项目申报材料\n| 项目牵头单位 | 运营部 |"))
	require.Len(t, answer.Citations, 1)
	require.Empty(t, answer.Parts[1].Citations)
	answer, _ = replay("甲项目申报材料的牵头单位是谁？",
		hit("form", "info", "visible", "甲项目申报材料\n乙项目申报材料\n| 项目牵头单位 | 运营部 |"))
	require.Empty(t, answer.Citations)
	const heading = "| 产品 | 期限 | 年化利率 |\r\n|---|---|---|\r\n| 青禾经营贷 | 1年 | 3.1% |\r\n"
	const selected = "| 青禾经营贷 | 3年 | 3.8% |"
	table := hit("table", "prices", "visible", heading+selected)
	answer, _ = replay("青禾经营贷三年期利率是多少？", table)
	require.Len(t, answer.Citations, 1)
	require.Equal(t, selected, answer.Citations[0].Sentence)
	require.Equal(t, 17+utf8.RuneCountInString(heading), answer.Citations[0].Start)
	answer, _ = replay("青禾经营贷年化利率是多少？", table)
	require.Equal(t, "related", answer.Outcome)
	answer, _ = replay("青禾经营贷各档年化利率是多少？", table)
	require.Equal(t, "related", answer.Outcome)
	table.Content = selected
	answer, _ = replay("青禾经营贷三年期利率是多少？", table)
	require.Equal(t, "related", answer.Outcome)
	require.Empty(t, answer.Citations)
	answer, _ = replay("青禾经营贷利率多少，最长期限多久，云桥周转贷利率多少，山海贷利率呢？",
		first, second, third, hit("fourth", "fourth", "visible", "山海贷年化利率为5%。"))
	require.Len(t, answer.Citations, 3)
	require.Len(t, answer.Parts, 4)
	require.Empty(t, answer.Parts[3].Citations)
	libs["visible"] = searchLibrary{kbRow: kbRow{ID: "visible", TenantID: 1}, Access: Access{Level: LevelSearchOnly}}
	answer, _ = replay(question, first, second)
	require.Len(t, answer.Citations, 1)
	require.False(t, answer.Documents[0].Readable)
	require.Empty(t, answer.Parts[1].Citations)
	answer, _ = replay("客户投诉如何处理？", hit("long", "long", "visible", "客户投诉"+strings.Repeat("登记", 50)+"。"))
	require.Equal(t, "related", answer.Outcome)
	answer, _ = replay("青禾经营贷利率是多少，13800000000的办理记录是什么？", first)
	payload, err := json.Marshal(maskAnswer(answer))
	require.NoError(t, err)
	require.NotContains(t, string(payload), "13800000000")
}
