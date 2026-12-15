package bankspace

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestBankAnswerGroundingLiteralEvidence(t *testing.T) {
	const tableHeading = "| 产品 | 期限 | 年化利率 |\r\n|---|---|---|\r\n"
	const tableRow = "| 青禾经营贷 | 3年 | 3.8% |"
	const duty = "项目负责人负责总体协调、重大事项决策和资源配置。"
	const isoLaunch = "移动服务平台V2.1于2026-11-06正式上线，新增批量查询。"

	for _, example := range []struct {
		name, question, spanText, claim, prefix string
	}{
		{
			name: "exact fee after prior sentence", question: "换卡费用是多少？",
			spanText: "换卡费用于当日确认。换卡费用为 10 元。", claim: "换卡费用为 10 元。",
			prefix: "换卡费用于当日确认。",
		},
		{
			name: "article after unrelated sentence", question: "经营贷年化利率是多少？",
			spanText: "具体条款见下文。第二条 经营贷年化利率为3.85%。", claim: "第二条 经营贷年化利率为3.85%。",
			prefix: "具体条款见下文。",
		},
		{
			name: "table row after header", question: "青禾经营贷三年期利率是多少？",
			spanText: tableHeading + tableRow, claim: tableRow, prefix: tableHeading,
		},
		{
			name: "question with format directive", question: "昆小智2.0何时面向全员上线？请引用原文。",
			spanText: "昆小智2.0于2026年8月28日面向全员上线。", claim: "昆小智2.0于2026年8月28日面向全员上线。",
		},
		{
			name: "statement with percent", question: "微光经营贷年化利率为4.25%？",
			spanText: "微光经营贷年化利率为4.25%。", claim: "微光经营贷年化利率为4.25%。",
		},
		{
			name: "positive owner", question: "授信审批和风险判断由谁负责？",
			spanText: "授信审批和风险判断由有权人员负责。", claim: "授信审批和风险判断由有权人员负责。",
		},
		{
			name: "negated owner kept verbatim", question: "授信审批和风险判断由谁负责？",
			spanText: "授信审批和风险判断不由有权人员负责。", claim: "授信审批和风险判断不由有权人员负责。",
		},
		{
			name: "duty", question: "项目负责人负责什么？",
			spanText: duty, claim: duty,
		},
		{
			name: "iso date launch", question: "移动服务平台V2.1什么时候上线？",
			spanText: isoLaunch, claim: isoLaunch,
		},
		{
			name: "tiered rate", question: "微光经营贷一年期的年化利率是多少？",
			spanText: "微光经营贷1年期年化利率为3.1%。", claim: "微光经营贷1年期年化利率为3.1%。",
		},
		{
			name: "leading qualifier kept verbatim", question: "微光经营贷年化利率是多少？",
			spanText: "原则上，微光经营贷年化利率为3.25%。", claim: "原则上，微光经营贷年化利率为3.25%。",
		},
		{
			name: "obsolete scope kept verbatim", question: "微光经营贷年化利率是多少？",
			spanText: "微光经营贷年化利率为3.25%，仅适用于旧版。", claim: "微光经营贷年化利率为3.25%，仅适用于旧版。",
		},
		{
			name: "uncertain statement kept verbatim", question: "普通转账手续费是多少？",
			spanText: "普通转账手续费尚未确定，去年收取两元。", claim: "普通转账手续费尚未确定，去年收取两元。",
		},
	} {
		t.Run(example.name, func(t *testing.T) {
			const startAt = 23
			span := b11Span(b11SpanSpec{
				ID: "e1", DocumentID: "doc-evidence", KBID: "kb-evidence", Title: "证据原文",
				ChunkID: "chunk-evidence", DocumentRevision: 3, ContentRevision: 4, ChunkIndex: 0,
				StartAt: startAt, Readable: true, Sentence: example.spanText,
			})
			snapshots, err := groundAgentAnswer(
				Answer{Question: example.question, Scope: "all"},
				b11OneClaimRaw(t, example.claim, "e1"),
				[]toolSpan{span},
			)
			require.NoError(t, err)
			require.Len(t, snapshots, 1)
			answer := snapshots[0]
			require.Equal(t, "answer", answer.Outcome)
			require.False(t, answer.Partial)
			require.Equal(t, example.claim+"[1]", answer.GeneratedAnswer)
			require.Len(t, answer.Citations, 1)
			citation := answer.Citations[0]
			wantStart := startAt + utf8.RuneCountInString(example.prefix)
			require.Equal(t, wantStart, citation.Start)
			require.Equal(t, wantStart+utf8.RuneCountInString(example.claim), citation.End)
			require.Equal(t, example.claim, citation.Sentence)
			require.Equal(t, "doc-evidence", answer.Documents[0].ID)
			require.Equal(t, 3, answer.Documents[0].Revision)
			require.Equal(t, 4, citation.Revision)
		})
	}
}

func TestBankAnswerGroundingRejectsDistortedEvidence(t *testing.T) {
	for _, example := range []struct {
		name, spanText, claim, wantErr string
	}{
		{
			name:     "wrong monetary number",
			spanText: "换卡费用为 10 元。",
			claim:    "换卡费用为 20 元。",
			wantErr:  "unsupported number or unit",
		},
		{
			name:     "stripped negation",
			spanText: "授信审批和风险判断不由有权人员负责。",
			claim:    "由有权人员负责。",
			wantErr:  "changes a related negation or qualifier",
		},
		{
			name:     "changed date",
			spanText: "渠道服务V3.0于2026年3月1日正式上线。",
			claim:    "渠道服务V3.0于2026年3月2日正式上线。",
			wantErr:  "unsupported number or unit",
		},
		{
			name:     "changed version number",
			spanText: "微光经营贷V2.10年化利率为3.25%。",
			claim:    "微光经营贷V2.2年化利率为3.25%。",
			wantErr:  "unsupported number or unit",
		},
		{
			name:     "number prefix bleed",
			spanText: "微光经营贷最长期限为36个月。",
			claim:    "微光经营贷最长期限为6个月。",
			wantErr:  "unsupported number or unit",
		},
		{
			name:     "number with negation stripped",
			spanText: "微光经营贷年化利率不是3.25%。",
			claim:    "微光经营贷年化利率为3.25%。",
			wantErr:  "changes a number's negation or qualifier",
		},
		{
			name:     "trailing scope stripped",
			spanText: "微光经营贷年化利率为3.25%，仅适用于旧版。",
			claim:    "微光经营贷年化利率为3.25%。",
			wantErr:  "changes a number's negation or qualifier",
		},
		{
			name:     "leading qualifier stripped",
			spanText: "原则上，微光经营贷年化利率为3.25%。",
			claim:    "微光经营贷年化利率为3.25%。",
			wantErr:  "changes a number's negation or qualifier",
		},
		{
			name:     "negation added",
			spanText: "微光经营贷年化利率为3.25%。",
			claim:    "微光经营贷年化利率不是3.25%。",
			wantErr:  "changes a number's negation or qualifier",
		},
		{
			name:     "uncertainty rewritten as fact",
			spanText: "普通转账手续费尚未确定，去年收取两元。",
			claim:    "普通转账手续费为两元。",
			wantErr:  "changes a related negation or qualifier",
		},
	} {
		t.Run(example.name, func(t *testing.T) {
			span := b11Span(b11SpanSpec{
				ID: "e1", DocumentID: "doc-evidence", KBID: "kb-evidence", Title: "证据原文",
				ChunkID: "chunk-evidence", DocumentRevision: 3, ContentRevision: 4, ChunkIndex: 0,
				StartAt: 23, Readable: true, Sentence: example.spanText,
			})
			_, err := groundAgentAnswer(
				Answer{Question: "请核对原文。", Scope: "all"},
				b11OneClaimRaw(t, example.claim, "e1"),
				[]toolSpan{span},
			)
			require.ErrorContains(t, err, example.wantErr)
		})
	}
}

func TestBankAnswerGroundingKeepsCitationVerbatim(t *testing.T) {
	const (
		prefix         = "换卡费用于当日确认。"
		sourceSentence = "换卡费用为 10 元。"
		claim          = "换卡费用为 10 元"
		startAt        = 23
	)
	span := b11Span(b11SpanSpec{
		ID: "e1", DocumentID: "doc-evidence", KBID: "kb-evidence", Title: "证据原文",
		ChunkID: "chunk-evidence", DocumentRevision: 3, ContentRevision: 4, ChunkIndex: 0,
		StartAt: startAt, Readable: true, Sentence: prefix + sourceSentence,
	})
	snapshots, err := groundAgentAnswer(
		Answer{Question: "换卡费用是多少？", Scope: "all"},
		b11OneClaimRaw(t, claim, "e1"),
		[]toolSpan{span},
	)
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	answer := snapshots[0]
	require.Equal(t, claim+"[1]", answer.GeneratedAnswer)
	require.False(t, answer.Partial)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
	}, answer.Parts)
	require.Len(t, answer.Citations, 1)
	citation := answer.Citations[0]
	wantStart := startAt + utf8.RuneCountInString(prefix)
	require.Equal(t, wantStart, citation.Start)
	require.Equal(t, wantStart+utf8.RuneCountInString(sourceSentence), citation.End)
	require.Equal(t, sourceSentence, citation.Sentence)
}

func TestBankAnswerGroundingMissingOnly(t *testing.T) {
	snapshots, err := groundAgentAnswer(
		Answer{Question: "青禾经营贷年化利率是多少？", Scope: "all"},
		b11Raw(t, nil, []string{"年化利率"}),
		nil,
	)
	require.NoError(t, err)
	require.Nil(t, snapshots)
}
