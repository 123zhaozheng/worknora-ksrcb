package bankspace

import (
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type b11ModelClaim struct {
	Text     string   `json:"text"`
	Evidence []string `json:"evidence"`
}

type b11SpanSpec struct {
	ID               string
	DocumentID       string
	KBID             string
	Title            string
	ChunkID          string
	DocumentRevision int
	ContentRevision  int
	ChunkIndex       int
	StartAt          int
	Readable         bool
	Restricted       bool
	UpdatedAt        time.Time
	Sentence         string
}

func b11Raw(t *testing.T, claims []b11ModelClaim, missing []string) string {
	t.Helper()
	if claims == nil {
		claims = []b11ModelClaim{}
	}
	if missing == nil {
		missing = []string{}
	}
	payload, err := json.Marshal(struct {
		Claims  []b11ModelClaim `json:"claims"`
		Missing []string        `json:"missing"`
	}{Claims: claims, Missing: missing})
	require.NoError(t, err)
	return string(payload)
}

func b11OneClaimRaw(t *testing.T, text string, evidence ...string) string {
	t.Helper()
	return b11Raw(t, []b11ModelClaim{{Text: text, Evidence: evidence}}, nil)
}

func b11Span(spec b11SpanSpec) toolSpan {
	return toolSpan{
		ID: spec.ID,
		Source: AnswerDocument{
			ID: spec.DocumentID, KBID: spec.KBID, Title: spec.Title, Library: spec.Title,
			Revision: spec.DocumentRevision, UpdatedAt: spec.UpdatedAt, Readable: spec.Readable,
		},
		Citation: Citation{
			DocumentID: spec.DocumentID, ChunkID: spec.ChunkID, ChunkIndex: spec.ChunkIndex,
			Revision: spec.ContentRevision, Start: spec.StartAt,
			End: spec.StartAt + utf8.RuneCountInString(spec.Sentence), Sentence: spec.Sentence,
		},
		Digest:     sha256.Sum256([]byte(spec.Sentence)),
		Restricted: spec.Restricted,
	}
}

func b11DefaultSpan(id, documentID, sentence string) toolSpan {
	return b11Span(b11SpanSpec{
		ID: id, DocumentID: documentID, KBID: "rules", Title: "测试制度",
		ChunkID: id + "-chunk", DocumentRevision: 9, ContentRevision: 5, ChunkIndex: 2,
		StartAt: 37, Readable: true, Sentence: sentence,
	})
}

func b11LastAnswer(t *testing.T, snapshots []Answer) Answer {
	t.Helper()
	require.NotEmpty(t, snapshots)
	return snapshots[len(snapshots)-1]
}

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

func TestBankAnswerGroundingCumulativeSnapshots(t *testing.T) {
	const (
		rate     = "青禾经营贷年化利率为3.1%。"
		term     = "青禾经营贷最长期限为三年。"
		question = "青禾经营贷的年化利率和最长期限分别是多少？"
	)
	const ratePrefix = "青禾经营贷说明。\r\n  "
	rateSpan := b11Span(b11SpanSpec{
		ID: "e1", DocumentID: "doc-first", KBID: "kb-visible", Title: "青禾经营贷",
		ChunkID: "chunk-rate", DocumentRevision: 9, ContentRevision: 7, ChunkIndex: 0,
		StartAt: 17, Readable: true, Sentence: ratePrefix + rate + "\r\n资料摘要。",
	})
	termSpan := b11Span(b11SpanSpec{
		ID: "e2", DocumentID: "doc-first", KBID: "kb-visible", Title: "青禾经营贷",
		ChunkID: "chunk-term", DocumentRevision: 9, ContentRevision: 8, ChunkIndex: 1,
		StartAt: 41, Readable: true, Sentence: term,
	})
	base := Answer{
		Question: question, Scope: "all",
		Retrieved: []AnswerDocument{{ID: "doc-first", Title: "青禾经营贷"}},
	}
	raw := b11Raw(t, []b11ModelClaim{
		{Text: rate, Evidence: []string{"e1"}},
		{Text: term, Evidence: []string{"e2"}},
	}, nil)

	snapshots, err := groundAgentAnswer(base, raw, []toolSpan{rateSpan, termSpan})
	require.NoError(t, err)
	require.Len(t, snapshots, 2)

	first := snapshots[0]
	require.Equal(t, "answer", first.Outcome)
	require.False(t, first.Partial)
	require.Equal(t, rate+"[1]", first.GeneratedAnswer)
	require.Len(t, first.Citations, 1)
	rateStart := 17 + utf8.RuneCountInString(ratePrefix)
	require.Equal(t, Citation{
		DocumentID: "doc-first", ChunkID: "chunk-rate", ChunkIndex: 0, Revision: 7,
		Start: rateStart, End: rateStart + utf8.RuneCountInString(rate), Sentence: rate,
	}, first.Citations[0])
	require.Len(t, first.Documents, 1)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
	}, first.Parts)

	last := snapshots[1]
	require.Equal(t, "answer", last.Outcome)
	require.False(t, last.Partial)
	require.Equal(t, rate+"[1]\n"+term+"[2]", last.GeneratedAnswer)
	require.Equal(t, []Citation{
		first.Citations[0],
		{
			DocumentID: "doc-first", ChunkID: "chunk-term", ChunkIndex: 1, Revision: 8,
			Start: 41, End: 41 + utf8.RuneCountInString(term), Sentence: term,
		},
	}, last.Citations)
	require.Len(t, last.Documents, 1)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
		{Field: "", Citations: []int{1}},
	}, last.Parts)
	require.Equal(t, base.Retrieved, last.Retrieved)
	require.Empty(t, base.Citations)
	require.Empty(t, base.Documents)
}

func TestBankAnswerGroundingMultiSourceClaims(t *testing.T) {
	const (
		report  = "报表服务V2.1于2026年5月2日上线。"
		channel = "渠道服务V3.0于2026年3月1日正式上线。"
	)
	reportSpan := b11Span(b11SpanSpec{
		ID: "e2", DocumentID: "doc-report", KBID: "kb-release", Title: "渠道服务与报表服务发布说明",
		ChunkID: "chunk-report", DocumentRevision: 4, ContentRevision: 2, ChunkIndex: 0,
		StartAt: 11, Readable: true, Sentence: report,
	})
	channelSpan := b11Span(b11SpanSpec{
		ID: "e1", DocumentID: "doc-channel", KBID: "kb-release", Title: "渠道服务与报表服务发布说明",
		ChunkID: "chunk-channel", DocumentRevision: 3, ContentRevision: 1, ChunkIndex: 1,
		StartAt: 25, Readable: true, Sentence: channel,
	})
	base := Answer{
		Question: "渠道服务V3.0与报表服务V2.1分别什么时候上线？",
		Scope:    SpacePersonal,
	}
	raw := b11Raw(t, []b11ModelClaim{
		{Text: report, Evidence: []string{"e2"}},
		{Text: channel, Evidence: []string{"e1"}},
	}, nil)

	snapshots, err := groundAgentAnswer(base, raw, []toolSpan{channelSpan, reportSpan})
	require.NoError(t, err)
	require.Len(t, snapshots, 2)
	require.Len(t, snapshots[0].Documents, 1)
	require.Equal(t, "doc-report", snapshots[0].Documents[0].ID)

	last := b11LastAnswer(t, snapshots)
	require.Equal(t, SpacePersonal, last.Scope)
	require.Equal(t, "answer", last.Outcome)
	require.False(t, last.Partial)
	require.Equal(t, report+"[1]\n"+channel+"[2]", last.GeneratedAnswer)
	require.Equal(t, []Citation{reportSpan.Citation, channelSpan.Citation}, last.Citations)
	require.Equal(t, []AnswerDocument{reportSpan.Source, channelSpan.Source}, last.Documents)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
		{Field: "", Citations: []int{1}},
	}, last.Parts)
}

func TestBankAnswerGroundingPartialAndMissing(t *testing.T) {
	const (
		rate     = "青禾经营贷年化利率为3.1%。"
		term     = "青禾经营贷最长期限为三年。"
		other    = "云桥周转贷年化利率为4.2%。"
		question = "青禾经营贷利率多少，最长期限多久，云桥周转贷利率多少，山海贷利率呢？"
	)
	rateSpan := b11DefaultSpan("e1", "doc-first", rate)
	termSpan := b11DefaultSpan("e2", "doc-first", term)
	otherSpan := b11DefaultSpan("e3", "doc-second", other)
	base := Answer{Question: question, Scope: "all"}

	raw := b11Raw(t, []b11ModelClaim{
		{Text: rate, Evidence: []string{"e1"}},
		{Text: term, Evidence: []string{"e2"}},
		{Text: other, Evidence: []string{"e3"}},
	}, []string{"山海贷利率"})
	snapshots, err := groundAgentAnswer(base, raw, []toolSpan{rateSpan, termSpan, otherSpan})
	require.NoError(t, err)
	require.Len(t, snapshots, 3)
	last := b11LastAnswer(t, snapshots)
	require.Equal(t, "answer", last.Outcome)
	require.True(t, last.Partial)
	require.Len(t, last.Parts, 4)
	require.Equal(t, []int{0}, last.Parts[0].Citations)
	require.Equal(t, []int{1}, last.Parts[1].Citations)
	require.Equal(t, []int{2}, last.Parts[2].Citations)
	require.Equal(t, "山海贷利率", last.Parts[3].Field)
	require.Empty(t, last.Parts[3].Citations)
	require.Len(t, last.Documents, 2)

	twoPartQuestion := "青禾经营贷的年化利率和最长期限分别是多少？"
	onlyRate := b11OneClaimRaw(t, rate, "e1")
	snapshots, err = groundAgentAnswer(Answer{Question: twoPartQuestion, Scope: "all"}, onlyRate, []toolSpan{rateSpan})
	require.NoError(t, err)
	last = b11LastAnswer(t, snapshots)
	require.False(t, last.Partial)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
	}, last.Parts)

	onlyRateWithMissing := b11Raw(t, []b11ModelClaim{
		{Text: rate, Evidence: []string{"e1"}},
	}, []string{"最长期限"})
	snapshots, err = groundAgentAnswer(
		Answer{Question: twoPartQuestion, Scope: "all"},
		onlyRateWithMissing,
		[]toolSpan{rateSpan},
	)
	require.NoError(t, err)
	last = b11LastAnswer(t, snapshots)
	require.True(t, last.Partial)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
		{Field: "最长期限", Citations: []int{}},
	}, last.Parts)

	missingOnly := b11Raw(t, nil, []string{"最长期限"})
	snapshots, err = groundAgentAnswer(Answer{Question: twoPartQuestion, Scope: "all"}, missingOnly, []toolSpan{rateSpan})
	require.NoError(t, err)
	require.Nil(t, snapshots)
}

func TestBankAnswerGroundingRejectsForgedClaims(t *testing.T) {
	const (
		rate = "青禾经营贷年化利率为3.1%。"
		term = "青禾经营贷最长期限为三年。"
	)
	rateSpan := b11DefaultSpan("e1", "doc-first", rate)
	termSpan := b11DefaultSpan("e2", "doc-first", term)
	base := Answer{Question: "青禾经营贷年化利率是多少？", Scope: "all"}

	t.Run("unknown evidence id", func(t *testing.T) {
		_, err := groundAgentAnswer(base, b11OneClaimRaw(t, rate, "e-unauthorized"), []toolSpan{rateSpan})
		require.ErrorContains(t, err, "unknown span")
	})

	t.Run("cited span must support claim numbers", func(t *testing.T) {
		_, err := groundAgentAnswer(base, b11OneClaimRaw(t, rate, "e2"), []toolSpan{rateSpan, termSpan})
		require.ErrorContains(t, err, "unsupported number or unit")
	})

	t.Run("invalid citation range", func(t *testing.T) {
		invalid := rateSpan
		invalid.Citation.End++
		_, err := groundAgentAnswer(base, b11OneClaimRaw(t, rate, "e1"), []toolSpan{invalid})
		require.ErrorContains(t, err, "invalid citation range")
	})

	t.Run("duplicate span id", func(t *testing.T) {
		_, err := groundAgentAnswer(base, b11OneClaimRaw(t, rate, "e1"), []toolSpan{rateSpan, rateSpan})
		require.ErrorContains(t, err, "duplicate tool span ID")
	})

	t.Run("strict response envelope", func(t *testing.T) {
		_, err := groundAgentAnswer(base, `{"claims":[],"missing":[],"extra":true}`, []toolSpan{rateSpan})
		require.ErrorContains(t, err, "exactly claims and missing")
	})
}

func TestBankAnswerGroundingSensitiveContent(t *testing.T) {
	const question = "预留电话13800000000对应的年化利率是多少？"
	const maskedSentence = "办理前联系〔已脱敏〕，青禾经营贷年化利率为3.1%。"

	maskedSpan := b11Span(b11SpanSpec{
		ID: "e1", DocumentID: "doc-masked", KBID: "kb-visible", Title: "办理说明",
		ChunkID: "chunk-masked", DocumentRevision: 2, ContentRevision: 3, ChunkIndex: 0,
		StartAt: 17, Readable: true, Sentence: maskedSentence,
	})
	base := Answer{Question: question, Scope: "all"}
	snapshots, err := groundAgentAnswer(base, b11OneClaimRaw(t, maskedSentence, "e1"), []toolSpan{maskedSpan})
	require.NoError(t, err)
	answer := b11LastAnswer(t, snapshots)
	require.Equal(t, maskedSentence+"[1]", answer.GeneratedAnswer)

	payload, err := json.Marshal(maskAnswer(answer))
	require.NoError(t, err)
	require.NotContains(t, string(payload), "13800000000")
	require.Contains(t, string(payload), "〔已脱敏〕")
	require.Equal(t, question, base.Question)

	const rawSentence = "办理前联系13800000000，青禾经营贷年化利率为3.1%。"
	rawSpan := b11Span(b11SpanSpec{
		ID: "e1", DocumentID: "doc-raw", KBID: "kb-visible", Title: "办理说明",
		ChunkID: "chunk-raw", DocumentRevision: 2, ContentRevision: 3, ChunkIndex: 0,
		StartAt: 17, Readable: true, Sentence: rawSentence,
	})
	_, err = groundAgentAnswer(base, b11OneClaimRaw(t, rawSentence, "e1"), []toolSpan{rawSpan})
	require.ErrorContains(t, err, "unsafe or empty")
	_, err = groundAgentAnswer(
		base,
		b11OneClaimRaw(t, "青禾经营贷年化利率为3.1%。", "e1"),
		[]toolSpan{rawSpan},
	)
	require.ErrorContains(t, err, "excerpt contains disallowed content")
}

func TestBankAnswerGroundingSourceLocations(t *testing.T) {
	t.Run("unicode offsets inside chunk window", func(t *testing.T) {
		const (
			prefix   = "第一条 本制度适用于本行。\r\n  "
			sentence = "第二条 经营贷年化利率为3.85%，最长期限为36个月。"
			suffix   = "\r\n第三条 按月还款。"
			startAt  = 37
		)
		content := prefix + sentence + suffix
		span := b11Span(b11SpanSpec{
			ID: "e1", DocumentID: "doc-rules", KBID: "rules", Title: "羊仔流程测试制度.txt",
			ChunkID: "chunk-rules", DocumentRevision: 9, ContentRevision: 5, ChunkIndex: 2,
			StartAt: startAt, Readable: true, Sentence: content,
		})
		base := Answer{Question: "经营贷年化利率是多少，最长期限多久？", Scope: "all"}
		snapshots, err := groundAgentAnswer(base, b11OneClaimRaw(t, sentence, "e1"), []toolSpan{span})
		require.NoError(t, err)
		answer := b11LastAnswer(t, snapshots)
		require.Len(t, answer.Citations, 1)

		citation := answer.Citations[0]
		wantStart := startAt + utf8.RuneCountInString(prefix)
		require.Equal(t, Citation{
			DocumentID: "doc-rules", ChunkID: "chunk-rules", ChunkIndex: 2, Revision: 5,
			Start: wantStart, End: wantStart + utf8.RuneCountInString(sentence), Sentence: sentence,
		}, citation)
		contentRunes := []rune(content)
		require.Equal(t, sentence, string(contentRunes[citation.Start-startAt:citation.End-startAt]))
		require.Equal(t, AnswerDocument{
			ID: "doc-rules", KBID: "rules", Title: "羊仔流程测试制度.txt", Library: "羊仔流程测试制度.txt",
			Revision: 9, Readable: true,
		}, answer.Documents[0])
		require.Equal(t, []AnswerPart{
			{Field: "", Citations: []int{0}},
		}, answer.Parts)
		require.False(t, answer.Partial)
	})

	t.Run("table row after header", func(t *testing.T) {
		const (
			heading = "| 产品 | 期限 | 年化利率 |\r\n|---|---|---|\r\n| 青禾经营贷 | 1年 | 3.1% |\r\n"
			row     = "| 青禾经营贷 | 3年 | 3.8% |"
			startAt = 12
		)
		span := b11Span(b11SpanSpec{
			ID: "e1", DocumentID: "doc-table", KBID: "rules", Title: "产品价格表",
			ChunkID: "chunk-table", DocumentRevision: 8, ContentRevision: 4, ChunkIndex: 1,
			StartAt: startAt, Readable: true, Sentence: heading + row,
		})
		base := Answer{Question: "青禾经营贷三年期利率是多少？", Scope: "all"}
		snapshots, err := groundAgentAnswer(base, b11OneClaimRaw(t, row, "e1"), []toolSpan{span})
		require.NoError(t, err)
		answer := b11LastAnswer(t, snapshots)
		require.False(t, answer.Partial)
		require.Equal(t, row+"[1]", answer.GeneratedAnswer)
		require.Len(t, answer.Citations, 1)
		citation := answer.Citations[0]
		wantStart := startAt + utf8.RuneCountInString(heading)
		require.Equal(t, wantStart, citation.Start)
		require.Equal(t, wantStart+utf8.RuneCountInString(row), citation.End)
		require.Equal(t, row, citation.Sentence)
		require.Equal(t, []AnswerPart{
			{Field: "", Citations: []int{0}},
		}, answer.Parts)
	})
}
