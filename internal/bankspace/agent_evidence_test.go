package bankspace

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func groundAgentTestSpan(id, documentID, sentence string, start int, readable bool) toolSpan {
	return toolSpan{
		ID: id,
		Source: AnswerDocument{
			ID:       documentID,
			Title:    "合成资料-" + documentID,
			Readable: readable,
		},
		Citation: Citation{
			DocumentID: documentID,
			ChunkID:    "chunk-" + documentID,
			ChunkIndex: 1,
			Revision:   2,
			Start:      start,
			End:        start + utf8.RuneCountInString(sentence),
			Sentence:   sentence,
		},
	}
}

func TestGroundAgentAnswerParaphraseAndRelevantCitation(t *testing.T) {
	span := groundAgentTestSpan(
		"e1",
		"doc-paraphrase",
		"前言。示例服务允许个人客户办理。其他说明不适用。",
		20,
		true,
	)
	base := Answer{
		ID:          "answer-paraphrase",
		Question:    "个人如何申请示例服务？",
		Scope:       SpacePersonal,
		Outcome:     "none",
		Watermarked: true,
	}
	raw := `{"claims":[{"text":"个人能够申请该服务","evidence":["e1"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(base, raw, []toolSpan{span})
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	answer := snapshots[0]
	require.Equal(t, base.ID, answer.ID)
	require.Equal(t, base.Question, answer.Question)
	require.True(t, answer.Watermarked)
	require.Equal(t, "answer", answer.Outcome)
	require.False(t, answer.Partial)
	require.Equal(t, "个人能够申请该服务[1]", answer.GeneratedAnswer)
	require.Len(t, answer.Documents, 1)
	require.Equal(t, "doc-paraphrase", answer.Documents[0].ID)
	require.Len(t, answer.Citations, 1)
	offset := utf8.RuneCountInString("前言。")
	quote := "示例服务允许个人客户办理。"
	require.Equal(t, 20+offset, answer.Citations[0].Start)
	require.Equal(t, 20+offset+utf8.RuneCountInString(quote), answer.Citations[0].End)
	require.Equal(t, quote, answer.Citations[0].Sentence)
	require.Equal(t, []AnswerPart{{Field: "", Citations: []int{0}}}, answer.Parts)
}

func TestGroundAgentAnswerEquivalentDateNotation(t *testing.T) {
	span := groundAgentTestSpan("e1", "doc-date", "项目登记日为2025年6月3日。", 0, true)
	for _, date := range []string{"2025-06-03", "2025年06月03日"} {
		raw := fmt.Sprintf(`{"claims":[{"text":"登记日为%s。","evidence":["e1"]}],"missing":[]}`, date)
		answers, err := groundAgentAnswer(Answer{}, raw, []toolSpan{span})
		require.NoError(t, err)
		require.Equal(t, span.Citation, answers[0].Citations[0])
	}
}

func TestGroundAgentAnswerRetainsBothDatesInSameChunk(t *testing.T) {
	span := groundAgentTestSpan("e1", "two-events", "首期登记日为2026年4月1日。确认日为2026年5月2日。", 20, true)
	raw := `{"claims":[{"text":"2026年4月1日登记，2026年5月2日确认。","evidence":["e1"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(Answer{Question: "何时登记并确认？"}, raw, []toolSpan{span})
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Equal(t, span.Citation, snapshots[0].Citations[0])
}

func TestGroundAgentAnswerMergesEvidenceAcrossSpans(t *testing.T) {
	first := groundAgentTestSpan("e1", "doc-term", "无关说明。方案甲期限为12个月。", 10, true)
	second := groundAgentTestSpan("e2", "doc-rate", "方案甲年化费率预计为3.20%。", 30, true)
	raw := `{"claims":[` +
		`{"text":"方案甲期限为12个月","evidence":["e1"]},` +
		`{"text":"方案甲期限12个月且年化费率预计为3.2%","evidence":["e2","e1"]}` +
		`],"missing":[]}`
	snapshots, err := groundAgentAnswer(Answer{Question: "方案甲期限和费率如何？"}, raw, []toolSpan{first, second})
	require.NoError(t, err)
	require.Len(t, snapshots, 2)
	require.Equal(t, "方案甲期限为12个月[1]", snapshots[0].GeneratedAnswer)
	last := snapshots[1]
	require.Equal(t, "方案甲期限为12个月[1]\n方案甲期限12个月且年化费率预计为3.2%[1][2]", last.GeneratedAnswer)
	require.Equal(t, []string{"doc-term", "doc-rate"}, []string{last.Documents[0].ID, last.Documents[1].ID})
	require.Len(t, last.Citations, 2)
	require.Equal(t, "方案甲期限为12个月。", last.Citations[0].Sentence)
	require.Equal(t, "方案甲年化费率预计为3.20%。", last.Citations[1].Sentence)
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
		{Field: "", Citations: []int{0, 1}},
	}, last.Parts)
	require.False(t, last.Partial)
}

func TestGroundAgentAnswerKeepsRelatedQualifiersAndNegation(t *testing.T) {
	qualifierSpan := groundAgentTestSpan("e1", "doc-qualifier", "预计方案乙期限约为12个月。", 5, true)
	negationSpan := groundAgentTestSpan("e2", "doc-negation", "方案丁不得提前终止。", 8, true)
	unrelatedSpan := groundAgentTestSpan(
		"e3",
		"doc-unrelated",
		"原则上旧方案暂停。\n方案丙期限为18个月。",
		12,
		true,
	)
	raw := `{"claims":[` +
		`{"text":"预计方案乙期限大约12个月","evidence":["e1"]},` +
		`{"text":"方案丁不允许提前终止","evidence":["e2"]},` +
		`{"text":"方案丙期限为18个月","evidence":["e3"]}` +
		`],"missing":[]}`
	snapshots, err := groundAgentAnswer(
		Answer{Question: "合成限定语问题"},
		raw,
		[]toolSpan{qualifierSpan, negationSpan, unrelatedSpan},
	)
	require.NoError(t, err)
	require.Len(t, snapshots, 3)
	last := snapshots[2]
	require.Equal(t, "预计方案乙期限大约12个月[1]\n方案丁不允许提前终止[2]\n方案丙期限为18个月[3]", last.GeneratedAnswer)
	require.Equal(t, "方案丙期限为18个月。", last.Citations[2].Sentence)
}

func TestGroundAgentAnswerRejectsWrongFactsAndMissingConditions(t *testing.T) {
	cases := []struct {
		name     string
		sentence string
		claim    string
	}{
		{"wrong_number", "方案甲期限为12个月。", "方案甲期限为24个月"},
		{"wrong_unit", "方案甲期限为12个月。", "方案甲期限为12年"},
		{"missing_percent_unit", "方案甲费率为3.2%。", "方案甲费率为3.2"},
		{"partial_decimal", "方案甲费率为3.25%。", "方案甲费率为3.2%"},
		{"date_fragment", "方案丁统计日为2026年3月5日。", "方案丁统计日为2026年3月"},
		{"omitted_forecast", "预计方案乙期限约为12个月。", "方案乙期限为12个月"},
		{"omitted_approx", "方案乙期限约为12个月。", "方案乙期限为12个月"},
		{"omitted_principle", "原则上，方案乙允许办理。", "方案乙允许办理"},
		{"flipped_negation", "方案丁不支持提前终止。", "方案丁支持提前终止"},
		{"unsupported_qualifier", "方案乙期限为12个月。", "预计方案乙期限约为12个月"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			span := groundAgentTestSpan("e1", "doc-reject", testCase.sentence, 10, true)
			raw := fmt.Sprintf(`{"claims":[{"text":%q,"evidence":["e1"]}],"missing":[]}`, testCase.claim)
			snapshots, err := groundAgentAnswer(Answer{Question: "合成校验问题"}, raw, []toolSpan{span})
			require.Error(t, err)
			require.Nil(t, snapshots)
		})
	}
}

func TestGroundAgentClauseScope(t *testing.T) {
	for _, tc := range []struct {
		source, claim string
		ok            bool
	}{
		{"说明（签署前删除）：以下数值为建议值。", "说明要求签署前删除。", true},
		{"本月可节约约【时长已脱敏】小时。", "本月可节约约脱敏值小时。", true},
		{"原则上：受理后5个工作日内回复。", "受理后5个工作日内回复。", false},
		{"年度目标为试点，力争形成示范成果。", "年度目标为试点，形成示范成果。", true},
		{"年度目标为试点，力争形成示范成果。", "年度目标为试点，已形成示范成果。", false},
		{"力争形成示范成果，推广服务应用。", "已形成示范成果。", false},
		{"力争形成示范成果8项。", "年度目标为试点，已形成示范成果8项。", false},
		{"旧方案不再受理，新方案期限为6个月。", "新方案期限为6个月。", true},
		{"旧方案预计为3个月，新方案期限为6个月。", "新方案期限为6个月。", true},
		{"旧方案期限为6个月，新方案预计为6个月。", "新方案为6个月。", false},
		{"旧方案可以提前支取，新方案不允许提前支取。", "新方案允许提前支取。", false},
		{"测算节约约【时长已脱敏】小时。", "测算节约约【时长已脱敏】小时。", true},
		{"测算节约约【时长已脱敏】小时。", "测算节约【时长已脱敏】小时。", false},
		{"测算节约约【时长已脱敏】小时。", "测算节约约【金额已脱敏】小时。", false},
		{"测算节约约【时长已脱敏】小时。", "测算节约约53小时。", false},
		{"本次公布的是申请量。", "据此无法认定已经获批的数量。", true},
		{"本次公布的是申请量。", "据此无法认定申请量不能作为已获批的数量。", false},
		{"本次公布的是申请量。", "据此无法认定申请量不得作为已获批的数量。", false},
		{"本次公布的是申请量。", "据此无法认定获批数量。实际为39件。", false},
		{"本次公布的是申请量。", "据此无法认定获批数量为39件。", false},
		{"本次公布的是申请量。", "申请量【1】。", false},
	} {
		t.Run(tc.claim, func(t *testing.T) {
			span := groundAgentTestSpan("e1", "doc", tc.source, 2, true)
			raw := fmt.Sprintf(`{"claims":[{"text":%q,"evidence":["e1"]}],"missing":[]}`, tc.claim)
			out, err := groundAgentAnswer(Answer{Question: "已经获批的数量？"}, raw, []toolSpan{span})
			if tc.ok {
				require.NoError(t, err)
				require.Len(t, out, 1)
			} else {
				require.Error(t, err)
				require.Empty(t, out)
			}
		})
	}
}

func TestGroundAgentDistinguishesLimitsFromFacts(t *testing.T) {
	span := groundAgentTestSpan("e1", "doc", "# 本月已批准申请\n计划受理新申请。", 0, true)
	base := Answer{Question: "是否已经批准新申请？"}
	raw := `{"claims":[{"text":"计划受理新申请。","evidence":["e1"]},{"limit":"已经批准新申请","evidence":["e1"]}],"missing":[]}`
	answers, err := groundAgentAnswer(base, raw, []toolSpan{span})
	require.NoError(t, err)
	require.Equal(t, "计划受理新申请。", answers[1].Citations[0].Sentence)
	require.Equal(t, "计划受理新申请。[1]\n据此无法认定已经批准新申请。[1]", answers[1].GeneratedAnswer)
	withoutMissing := strings.Replace(raw, `,"missing":[]`, "", 1)
	again, err := groundAgentAnswer(base, withoutMissing, []toolSpan{span})
	require.NoError(t, err)
	require.Equal(t, answers, again)
	for _, bad := range []string{
		`{"text":"已批准","limit":"已经批准新申请","evidence":["e1"]}`,
		`{"limit":"已经批准新申请","evidence":["e2"]}`,
		`{"limit":"已经批准新申请，额度为12万元","evidence":["e1"]}`,
	} {
		_, err := groundAgentAnswer(base, `{"claims":[`+bad+`],"missing":[]}`, []toolSpan{span})
		require.Error(t, err)
	}
}

func TestGroundAgentPreservesExplicitTableHeading(t *testing.T) {
	const source = "| 项目 | **建议值** |\n| --- | --- |\n| 轮班 | 安排早班6人。 |"
	span := groundAgentTestSpan("e1", "shifts", source, 0, true)
	const raw = `{"claims":[{"text":"安排早班6人。","evidence":["e1"]}],"missing":[]}`
	answers, err := groundAgentAnswer(Answer{}, raw, []toolSpan{span})
	require.NoError(t, err)
	require.Equal(t, "（建议值）安排早班6人。[1]", answers[0].GeneratedAnswer)
	require.Contains(t, answers[0].Citations[0].Sentence, "**建议值**")
	require.Empty(t, groundAgentTableLabel("建议值为6人。", []string{source}))
	require.Empty(t, groundAgentTableLabel("实际5人。", []string{"| 项目 | 目标值 | 实际值 |\n| 轮班 | 6人 | 5人 |"}))
	require.Empty(t, groundAgentTableLabel("据此无法认定已经排班。", []string{source}))
	require.Empty(t, groundAgentTableLabel("安排早班6人。", []string{source, "其他资料"}))
}

func TestGroundAgentAvoidsUnrelatedLongPassages(t *testing.T) {
	quote := "春季班报名费为30元。"
	source := "冬季班报名费为50元。" + strings.Repeat("假期活动安排。", 300) + quote
	span := groundAgentTestSpan("e1", "doc", source, 7, true)
	citation, _, err := groundAgentSelectCitation("春季班的报名费是30元。", span)
	require.NoError(t, err)
	require.Equal(t, quote, citation.Sentence)
}

func TestGroundAgentIncludesHeaderAndSupportingRows(t *testing.T) {
	source := "| 城市 | 受理日 |\n| --- | --- |\n| 江州 | 周二 |\n| 青城 | 周四 |"
	span := groundAgentTestSpan("e1", "doc", source, 7, true)
	citation, _, err := groundAgentSelectCitation("江州周二、青城周四受理。", span)
	require.NoError(t, err)
	require.Equal(t, source, citation.Sentence)
}

func TestGroundAgentAnswerSearchOnlyUsesFixedExcerptWindow(t *testing.T) {
	sentence := strings.Repeat("示", 40) + "额度为100元" + strings.Repeat("附", 60) + "。"
	span := groundAgentTestSpan("e1", "doc-excerpt", sentence, 50, false)
	span.Restricted = true
	raw := `{"claims":[{"text":"额度为100元","evidence":["e1"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(Answer{Question: "合成摘答"}, raw, []toolSpan{span})
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Equal(t, 50, snapshots[0].Citations[0].Start)
	require.Equal(t, 50+100, snapshots[0].Citations[0].End)
	require.Equal(t, 100, utf8.RuneCountInString(snapshots[0].Citations[0].Sentence))

	beyond := groundAgentTestSpan("e2", "doc-beyond", strings.Repeat("甲", 100)+"额度为100元。", 5, false)
	beyond.Restricted = true
	snapshots, err = groundAgentAnswer(Answer{Question: "合成摘答"}, raw, []toolSpan{beyond})
	require.Error(t, err)
	require.Nil(t, snapshots)

	firstWindow := groundAgentTestSpan("e1", "doc-window", "示例甲项成立。", 10, false)
	firstWindow.Restricted = true
	secondWindow := groundAgentTestSpan("e2", "doc-window", "示例乙项成立。", 60, false)
	secondWindow.Restricted = true
	secondWindow.Citation.ChunkID = "chunk-other"
	raw = `{"claims":[{"text":"示例甲项成立","evidence":["e1"]},{"text":"示例乙项成立","evidence":["e2"]}],"missing":[]}`
	snapshots, err = groundAgentAnswer(Answer{Question: "合成窗口"}, raw, []toolSpan{firstWindow, secondWindow})
	require.Error(t, err)
	require.Nil(t, snapshots)
}

func TestGroundAgentAnswerPartsMissingAndSafety(t *testing.T) {
	span := groundAgentTestSpan("e1", "doc-missing", "方案甲期限为12个月。", 1, true)
	raw := `{"claims":[{"text":"方案甲期限为12个月","evidence":["e1"]}],` +
		`"missing":["费用","费用。实际为99元"]}`
	snapshots, err := groundAgentAnswer(
		Answer{Question: "方案甲期限多久，费用是多少？"},
		raw,
		[]toolSpan{span},
	)
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.True(t, snapshots[0].Partial)
	require.NotContains(t, snapshots[0].GeneratedAnswer, "99元")
	require.NotContains(t, snapshots[0].GeneratedAnswer, "实际为")
	require.Equal(t, []AnswerPart{
		{Field: "", Citations: []int{0}},
		{Field: "费用", Citations: []int{}},
		{Field: groundAgentGenericMissing, Citations: []int{}},
	}, snapshots[0].Parts)
}

func TestGroundAgentAnswerStrictEnvelopeAndLimits(t *testing.T) {
	span := groundAgentTestSpan("e1", "doc-json", "合成事实成立。", 3, true)
	invalid := []string{
		``,
		`not json`,
		`{"claims":[],"missing":[],"extra":true}`,
		`{"claims":[],"claims":[],"missing":[]}`,
		`{"claims":null,"missing":[]}`,
		`{"claims":[],"missing":[]} {}`,
		`{"claims":[{"text":"合成事实成立","evidence":["e1"],"field":"x"}],"missing":[]}`,
		`{"claims":[{"text":"联系 demo@example.com","evidence":["e1"]}],"missing":[]}`,
		`{"claims":[{"text":"合成事实成立","evidence":["e9"]}],"missing":[]}`,
	}
	for _, raw := range invalid {
		snapshots, err := groundAgentAnswer(Answer{}, raw, []toolSpan{span})
		require.Error(t, err, raw)
		require.Nil(t, snapshots, raw)
	}
	snapshots, err := groundAgentAnswer(
		Answer{},
		`{"claims":[],"missing":["保留问题项"]}`,
		nil,
	)
	require.NoError(t, err)
	require.Nil(t, snapshots)

	spans := make([]toolSpan, 0, 13)
	evidence := make([]string, 0, 13)
	for index := 1; index <= 13; index++ {
		id := fmt.Sprintf("e%d", index)
		spans = append(spans, groundAgentTestSpan(id, fmt.Sprintf("doc-%d", index), "合成事实成立。", 1, true))
		evidence = append(evidence, fmt.Sprintf("%q", id))
	}
	raw12 := fmt.Sprintf(`{"claims":[{"text":"合成事实成立","evidence":[%s]}],"missing":[]}`, strings.Join(evidence[:12], ","))
	snapshots, err = groundAgentAnswer(Answer{}, raw12, spans)
	require.NoError(t, err)
	require.Len(t, snapshots[0].Citations, 12)
	raw13 := fmt.Sprintf(`{"claims":[{"text":"合成事实成立","evidence":[%s]}],"missing":[]}`, strings.Join(evidence, ","))
	snapshots, err = groundAgentAnswer(Answer{}, raw13, spans)
	require.Error(t, err)
	require.Nil(t, snapshots)
}

func TestGroundAgentAnswerVersionedName(t *testing.T) {
	const (
		firstStart  = 120
		secondStart = 240
		nameQuote   = "本部部署星桥3.0，支持跨区填报。"
	)
	firstSource := "员工在线申报须在5个工作日内办结（见图3）。"
	secondSource := nameQuote + "\n维护记录为20个工作日。"
	first := groundAgentTestSpan("e1", "doc-starbridge", firstSource, firstStart, true)
	second := groundAgentTestSpan("e2", "doc-starbridge", secondSource, secondStart, true)
	first.Citation.ChunkID, first.Citation.ChunkIndex = "chunk-ops", 1
	second.Citation.ChunkID, second.Citation.ChunkIndex = "chunk-name", 2
	for _, span := range []*toolSpan{&first, &second} {
		span.Source.Title = "星桥3.0使用说明.docx"
		span.Source.Version, span.Source.Revision = "当前版", 3
		span.Citation.Revision = 3
	}
	base := Answer{Question: "合成版本名称校验"}
	raw := `{"claims":[{"text":"星桥3.0支持在线申报。","evidence":["e1"]}],"missing":[]}`
	answers, err := groundAgentAnswer(base, raw, []toolSpan{first, second})
	require.NoError(t, err)
	require.Len(t, answers, 1)
	answer := answers[0]
	require.Equal(t, "星桥3.0支持在线申报。[1][2]", answer.GeneratedAnswer)
	require.Len(t, answer.Documents, 1)
	require.Len(t, answer.Citations, 2)
	require.Equal(t, []string{"chunk-ops", "chunk-name"}, []string{answer.Citations[0].ChunkID, answer.Citations[1].ChunkID})
	require.Equal(t, []string{firstSource, nameQuote}, []string{answer.Citations[0].Sentence, answer.Citations[1].Sentence})
	require.Equal(t, [][2]int{
		{firstStart, firstStart + utf8.RuneCountInString(firstSource)},
		{secondStart, secondStart + utf8.RuneCountInString(nameQuote)},
	}, [][2]int{
		{answer.Citations[0].Start, answer.Citations[0].End},
		{answer.Citations[1].Start, answer.Citations[1].End},
	})
	reject := func(spans []toolSpan, modelOutput string) {
		t.Helper()
		snapshots, err := groundAgentAnswer(base, modelOutput, spans)
		require.Error(t, err)
		require.Nil(t, snapshots)
	}
	reject([]toolSpan{first}, raw)
	title := second
	title.Citation.Sentence = "# 星桥3.0使用说明.docx"
	title.Citation.End = secondStart + utf8.RuneCountInString(title.Citation.Sentence)
	reject([]toolSpan{first, title}, raw)
	reject([]toolSpan{first, title}, strings.Replace(raw, `["e1"]`, `["e1","e2"]`, 1))
	reject([]toolSpan{first, second}, strings.Replace(raw, "星桥3.0", "星桥3.00", 1))
	otherDocument := second
	otherDocument.Source.ID, otherDocument.Citation.DocumentID = "doc-other", "doc-other"
	reject([]toolSpan{first, otherDocument}, raw)
	oldVersion := second
	oldVersion.Source.Version, oldVersion.Source.Revision, oldVersion.Citation.Revision = "旧版", 2, 2
	reject([]toolSpan{first, oldVersion}, raw)
	searchOnly := second
	searchOnly.Source.Readable, searchOnly.Action, searchOnly.Restricted = false, "search_knowledge", true
	reject([]toolSpan{first, searchOnly}, raw)
	wrongRaw := `{"claims":[{"text":"星桥3.0支持在线申报，须在20个工作日内办结。","evidence":["e1"]}],"missing":[]}`
	reject([]toolSpan{first, second}, wrongRaw)
}

func TestGroundAgentAnswerCorrectionContext(t *testing.T) {
	const (
		question   = "方案丁是否支持提前终止？"
		wrongClaim = "方案丁支持提前终止"
	)
	correctSpan := groundAgentTestSpan("e1", "doc-correction", "方案甲期限为12个月。", 10, true)
	wrongSpan := groundAgentTestSpan("e2", "doc-correction", "方案丁不支持提前终止。", 30, true)
	raw := fmt.Sprintf(
		`{"claims":[{"text":"方案甲期限为12个月","evidence":["e1"]},{"text":%q,"evidence":["e2"]}],"missing":[]}`,
		wrongClaim,
	)
	snapshots, err := groundAgentAnswer(Answer{Question: question}, raw, []toolSpan{correctSpan, wrongSpan})
	require.Error(t, err)
	require.Nil(t, snapshots)
	var claimErr *groundAgentClaimError
	require.ErrorAs(t, err, &claimErr)
	require.Equal(t, 1, claimErr.Index)
	require.NotEmpty(t, err.Error())
	hint := answerCorrectionPrompt(question, raw, err, []toolSpan{correctSpan, wrongSpan})
	require.Contains(t, hint, "e2")
	require.NotContains(t, hint, "e1")
	require.Contains(t, hint, "否定条件")
	for _, sensitive := range []string{question, wrongClaim, wrongSpan.Citation.Sentence} {
		require.NotContains(t, err.Error(), sensitive)
		require.NotContains(t, hint, sensitive)
	}
}

func TestGroundAgentAnswerCrossDocumentScope(t *testing.T) {
	exhibit := groundAgentTestSpan("e1", "doc-exhibit", "展品经核验后在分馆间流转。", 0, true)
	outcome := groundAgentTestSpan("e2", "doc-outcome", "成果经核验后对外展示。", 0, true)
	spans := []toolSpan{exhibit, outcome}
	base := Answer{Question: "两个项目都经核验后对外展示吗？"}
	rejected := `{"claims":[{"text":"两个项目均经核验后对外展示。","evidence":["e1","e2"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(base, rejected, spans)
	require.Error(t, err)
	require.Nil(t, snapshots)
	single := strings.Replace(rejected, `"e1","e2"`, `"e1"`, 1)
	_, err = groundAgentAnswer(base, single, spans)
	require.ErrorContains(t, err, "unsupported shared scope")
	require.Contains(t, answerCorrectionPrompt(base.Question, single, err, spans), "共同步骤")
	sameDoc := groundAgentTestSpan("e3", "doc-exhibit", "该展品由分馆接收。", 20, true)
	_, err = groundAgentAnswer(base, strings.Replace(rejected, "e2", "e3", 1), []toolSpan{exhibit, sameDoc})
	require.ErrorContains(t, err, "unsupported shared scope")
	oneAudience := `{"claims":[{"text":"多份报告都写明经核验后对外展示。","evidence":["e2"]}],"missing":[]}`
	_, err = groundAgentAnswer(base, oneAudience, spans)
	require.ErrorContains(t, err, "unsupported shared scope")
	accepted := `{"claims":[` +
		`{"text":"两个项目都需先核验。","evidence":["e1","e2"]},` +
		`{"text":"成果经核验后对外展示。","evidence":["e2"]},` +
		`{"limit":"两个项目均对外展示","evidence":["e1","e2"]}` +
		`],"missing":[]}`
	snapshots, err = groundAgentAnswer(base, accepted, spans)
	require.NoError(t, err)
	require.Len(t, snapshots, 3)
	want := "两个项目都需先核验。[1][2]\n" +
		"成果经核验后对外展示。[2]\n" +
		"据此无法认定两个项目均对外展示。[1][2]"
	require.Equal(t, want, snapshots[2].GeneratedAnswer)
}

func TestGroundAgentAnswerSharedAnchors(t *testing.T) {
	north := groundAgentTestSpan("e1", "doc-north", "北站共同组织公益活动。北站在广场核实车票后放行。", 10, true)
	south := groundAgentTestSpan("e2", "doc-south", "南站查验证件后允许通过。", 20, true)
	raw := `{"claims":[` +
		`{"text":"北站核实车票后放行。","evidence":["e1"]},` +
		`{"text":"南站查验证件后允许通过。","evidence":["e2"]},` +
		`{"text":"两处的共同步骤是先作检查。","evidence":["e1","e2"]}` +
		`],"missing":[]}`
	answers, err := groundAgentAnswer(
		Answer{Question: "两处的共同步骤是什么？"}, raw, []toolSpan{north, south},
	)
	require.NoError(t, err)
	require.Len(t, answers, 3)
	answer := answers[2]
	require.Len(t, answer.Parts, 3)
	cited := ""
	for _, index := range answer.Parts[2].Citations {
		cited += answer.Citations[index].Sentence
	}
	require.Contains(t, cited, "核实车票")
	require.Contains(t, cited, "查验证件")
	require.NotContains(t, cited, "共同组织公益活动")
}

func TestGroundAgentAnswerDatedMeasures(t *testing.T) {
	const source = "截至2025年6月30日，甲类贷款余额为120万元。截至2025年12月31日，甲类贷款余额为150万元。"
	span := groundAgentTestSpan("e1", "doc-dated-measures", source, 40, true)
	base := Answer{Question: "甲类贷款在这两个统计时点的余额分别是多少？"}
	raw := `{"claims":[` +
		`{"text":"截至2025年6月30日，甲类贷款余额为120万元。","evidence":["e1"]},` +
		`{"text":"截至2025年12月31日，甲类贷款余额为150万元。","evidence":["e1"]}` +
		`],"missing":[]}`
	snapshots, err := groundAgentAnswer(base, raw, []toolSpan{span})
	require.NoError(t, err)
	require.Len(t, snapshots, 2)
	for _, text := range []string{
		"甲类贷款余额为120万元，统计日期为2025年6月30日。",
		"2025年6月30日和2025年12月31日的甲类贷款余额分别为120万元、150万元。",
	} {
		claim := fmt.Sprintf(`{"claims":[{"text":%q,"evidence":["e1"]}],"missing":[]}`, text)
		_, err := groundAgentAnswer(base, claim, []toolSpan{span})
		require.NoError(t, err)
	}
	expected := []struct {
		date    string
		measure string
	}{
		{"2025年6月30日", "120万元"},
		{"2025年12月31日", "150万元"},
	}
	for index, want := range expected {
		var matched *Citation
		for citationIndex := range snapshots[index].Citations {
			citation := &snapshots[index].Citations[citationIndex]
			if strings.Contains(citation.Sentence, want.date) && strings.Contains(citation.Sentence, want.measure) {
				matched = citation
				break
			}
		}
		require.NotNil(t, matched, "claim %d should cite its dated measure", index)
		require.Equal(t, span.Citation.DocumentID, matched.DocumentID)
		require.Equal(t, span.Citation.ChunkID, matched.ChunkID)
		runes := []rune(span.Citation.Sentence)
		start := matched.Start - span.Citation.Start
		end := matched.End - span.Citation.Start
		require.GreaterOrEqual(t, start, 0)
		require.GreaterOrEqual(t, end, start)
		require.LessOrEqual(t, end, len(runes))
		require.Equal(t, matched.Sentence, string(runes[start:end]))
	}
	rejected := []struct {
		name string
		raw  string
	}{
		{
			name: "date_after_measure",
			raw:  `{"claims":[{"text":"甲类贷款余额为150万元，统计日期为2025年6月30日。","evidence":["e1"]}],"missing":[]}`,
		},
		{
			name: "swapped_in_one_sentence",
			raw:  `{"claims":[{"text":"截至2025年6月30日为150万元，截至2025年12月31日为120万元。","evidence":["e1"]}],"missing":[]}`,
		},
		{
			name: "swapped_parallel_list",
			raw:  `{"claims":[{"text":"2025年6月30日和2025年12月31日的甲类贷款余额分别为150万元、120万元。","evidence":["e1"]}],"missing":[]}`,
		},
		{
			name: "wrong_date",
			raw:  `{"claims":[{"text":"截至2025年6月30日，甲类贷款余额为150万元。","evidence":["e1"]}],"missing":[]}`,
		},
		{
			name: "wrong_unit",
			raw:  `{"claims":[{"text":"截至2025年6月30日，甲类贷款余额为120亿元。","evidence":["e1"]}],"missing":[]}`,
		},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			snapshots, err := groundAgentAnswer(base, testCase.raw, []toolSpan{span})
			require.Error(t, err)
			require.Nil(t, snapshots)
		})
	}
}
