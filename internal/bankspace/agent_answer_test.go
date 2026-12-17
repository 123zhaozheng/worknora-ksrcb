package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func newAgentAnswerTest(t *testing.T) (*fixture, Actor, *agentExecutor, *qaRunnerChatClient) {
	t.Helper()
	return newAgentAnswerTestWithText(t, []string{"登记日为2026年6月2日。", "确认日为2026年6月9日。"})
}

func newAgentAnswerTestWithText(t *testing.T, contents []string) (*fixture, Actor, *agentExecutor, *qaRunnerChatClient) {
	t.Helper()
	f, _, models := newModelCheckFixture(t)
	require.NoError(t, f.db.AutoMigrate(&answerAudit{}, &types.Chunk{}))
	actor := f.user("qa-reader", false)
	kb := f.kb(actor, "办理事项")
	configureGenerationPolicy(t, f, &models.model, models.model.ID)
	chunks := readDocumentTestAddDocument(t, f, kb, actor.TenantID, "agent-doc", contents)
	f.svc.search.libraries = &toolSearchTestKBService{knowledge: map[string]*types.KnowledgeBase{
		kb: toolSearchTestPublicKB(kb, "办理事项", actor.TenantID, ""),
	}}
	f.svc.search.documents = &toolSearchTestDocumentService{docs: []*types.Knowledge{{ID: "agent-doc", KnowledgeBaseID: kb, TenantID: actor.TenantID}}}
	client := &qaRunnerChatClient{}
	models.chat = client
	client.streamFn = func(ctx context.Context, messages []chat.Message, options chat.ChatOptions, send func(types.StreamResponse) bool) error {
		last := messages[len(messages)-1]
		var frames []types.StreamResponse
		switch {
		case last.Role == "user":
			if !strings.Contains(last.Content, "本轮目录回执") || strings.Contains(last.Content, kb) {
				return errors.New("bad catalog")
			}
			begin := strings.Index(last.Content, `"kb_id":"`)
			if begin < 0 {
				return errors.New("no library handle")
			}
			handle := strings.Split(last.Content[begin:], `"`)[3]
			frames = qaRunnerToolFrames(qaToolCall("doc-list", ToolActionListDocuments, fmt.Sprintf(`{"kb_id":%q}`, handle)))
		case last.ToolCallID == "doc-list":
			var receipt struct {
				Items []struct {
					Document string `json:"document_id"`
				} `json:"items"`
			}
			if json.Unmarshal([]byte(last.Content), &receipt) != nil || len(receipt.Items) != 1 {
				return errors.New("no document")
			}
			frames = qaRunnerToolFrames(qaToolCall("doc-read", ToolActionReadDocument, fmt.Sprintf(`{"id":%q}`, receipt.Items[0].Document)))
		case last.ToolCallID == "doc-read":
			if !strings.Contains(last.Content, "e2") {
				return errors.New("missing neighbour")
			}
			frames = qaRunnerFinalFrames(`{"claims":[{"text":"登记日为2026年6月2日。","evidence":["e1"]},{"text":"确认日为2026年6月9日。","evidence":["e2"]}],"missing":[]}`)
		default:
			return errors.New("unexpected model turn")
		}
		return qaRunnerSend(ctx, send, frames...)
	}
	return f, actor, &agentExecutor{service: f.svc, chunks: &readDocumentTestChunkService{chunks: chunks}}, client
}

func sampleAgentQuestion(id string) agentQuestion {
	return agentQuestion{Question: Question{Query: "何时登记，何时确认？", Scope: "personal"}, RequestID: id, SessionID: "answer-session"}
}

func TestAgentAnswerAuditsBeforeSegmentsAndReplaysOnce(t *testing.T) {
	f, actor, executor, client := newAgentAnswerTest(t)
	ctx := retrievalWebContext(t, actor, actor.TenantID)
	question := sampleAgentQuestion("two-dates")
	var events []AnswerEvent
	answer, err := executor.run(ctx, actor, question, func(event AnswerEvent) error {
		recorded, err := AgentDeliveries(f.db, actor, event.RequestID)
		require.NoError(t, err)
		require.Len(t, recorded, event.Seq)
		require.Equal(t, event.Kind, recorded[event.Seq-1].Kind)
		events = append(events, event)
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, "answer", answer.Outcome)
	require.Len(t, answer.Citations, 2)
	require.Contains(t, answer.GeneratedAnswer, "[2]")
	require.Len(t, events, 6)
	require.Equal(t, AgentDeliveryGovernance, events[2].Kind)
	require.Empty(t, events[2].Answer.GeneratedAnswer)
	require.Len(t, events[3].Answer.Citations, 1)
	require.Len(t, events[4].Answer.Citations, 2)
	require.Equal(t, AgentDeliveryFinal, events[5].Kind)
	attempts, err := AgentToolAttempts(f.db, actor, question.RequestID)
	require.NoError(t, err)
	require.Equal(t, listKnowledgeBases, attempts[0].Tool)
	require.Equal(t, 3, client.streamCount())
	require.Contains(t, executor.memory.history(ctx, f.svc, actor, "personal", question.SessionID), "何时登记")
	var replay []AnswerEvent
	again, err := executor.run(ctx, actor, question, func(ev AnswerEvent) error { replay = append(replay, ev); return nil })
	require.NoError(t, err)
	require.Equal(t, answer.GeneratedAnswer, again.GeneratedAnswer)
	require.Len(t, replay, len(events))
	require.Equal(t, 3, client.streamCount())
	records, err := f.svc.answerHistory(ctx, actor, "")
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.NoError(t, f.db.Exec("UPDATE knowledges SET document_revision=document_revision+1 WHERE id=?", "agent-doc").Error)
	_, err = executor.run(ctx, actor, question, nil)
	require.Error(t, err)
	require.Empty(t, executor.memory.history(ctx, f.svc, actor, "personal", question.SessionID))
}

func TestAgentAnswerCorrectsUnverifiedClaimOnce(t *testing.T) {
	for _, valid := range []bool{true, false} {
		f, actor, executor, client := newAgentAnswerTest(t)
		ctx := retrievalWebContext(t, actor, actor.TenantID)
		normal := client.streamFn
		const wrong = `{"claims":[{"text":"登记日为2026年6月8日。","evidence":["e1"]}],"missing":[]}`
		client.streamFn = func(ctx context.Context, input []chat.Message, opts chat.ChatOptions, send func(types.StreamResponse) bool) error {
			if input[len(input)-1].ToolCallID == "doc-read" {
				return qaRunnerSend(ctx, send, qaRunnerFinalFrames(wrong)...)
			}
			return normal(ctx, input, opts, send)
		}
		client.chatFn = func(ctx context.Context, input []chat.Message, opts chat.ChatOptions) (*types.ChatResponse, error) {
			require.Empty(t, opts.Tools)
			require.NotContains(t, fmt.Sprint(input), "6月8日")
			text := wrong
			if valid {
				text = strings.ReplaceAll(wrong, "6月8日", "6月2日")
			}
			return &types.ChatResponse{Content: text, FinishReason: "stop"}, nil
		}
		answer, err := executor.run(ctx, actor, sampleAgentQuestion("correction"), nil)
		require.Len(t, client.chatCalls, 1)
		if valid {
			require.NoError(t, err)
			require.Contains(t, answer.GeneratedAnswer, "6月2日")
		} else {
			require.ErrorIs(t, err, ErrUnavailable)
			require.Empty(t, answer.GeneratedAnswer)
			deliveries, readErr := AgentDeliveries(f.db, actor, "correction")
			require.NoError(t, readErr)
			require.NotEmpty(t, deliveries)
			last := deliveries[len(deliveries)-1]
			require.Equal(t, AgentDeliveryInterrupted, last.Kind)
			require.Contains(t, last.Content, "原文核验")
			require.NotContains(t, last.Content, "6月8日")
		}
		var attempts int64
		require.NoError(t, f.db.Table("bank_agent_tool_attempts").Where("tool = ?", "chat_model").Count(&attempts).Error)
		require.Equal(t, int64(4), attempts)
	}
}

func TestAgentAnswerOptionalReviewUsesOnlyItsOwnTask(t *testing.T) {
	for _, finish := range []string{"stop", "length", "incomplete", "timeout"} {
		t.Run(finish, func(t *testing.T) {
			_, actor, executor, client := newAgentAnswerTestWithText(t, []string{
				"|事项|日期|\n|登记日|2026年6月2日|", "确认日为2026年6月9日。确认后发放回执。",
			})
			client.chatFn = func(ctx context.Context, input []chat.Message, opts chat.ChatOptions) (*types.ChatResponse, error) {
				require.Empty(t, opts.Tools)
				require.Equal(t, "system", input[0].Role)
				require.Equal(t, answerSupplementInstruction, input[0].Content)
				require.Contains(t, input[len(input)-1].Content, "确认日为2026年6月9日。")
				require.Equal(t, "tool", input[len(input)-2].Role)
				require.Equal(t, "doc-read", input[len(input)-2].ToolCallID)
				require.Contains(t, input[len(input)-2].Content, "确认后发放回执。")
				if finish == "timeout" {
					return nil, context.DeadlineExceeded
				}
				if finish == "incomplete" {
					return nil, nil
				}
				return &types.ChatResponse{
					Content:      `{"claims":[{"text":"确认后发放回执。","evidence":["e2"]}],"missing":[]}`,
					FinishReason: finish,
				}, nil
			}
			ctx := retrievalWebContext(t, actor, actor.TenantID)
			input := sampleAgentQuestion("review")
			input.Query = "何时登记、确认，确认后发什么？"
			answer, err := executor.run(ctx, actor, input, nil)
			require.NoError(t, err)
			require.Len(t, client.chatCalls, 1)
			require.Contains(t, answer.GeneratedAnswer, "登记日为2026年6月2日。")
			require.Equal(t, finish == "stop", strings.Contains(answer.GeneratedAnswer, "确认后发放回执。"))
		})
	}
}

func TestAgentAnswerVerifiedSupplement(t *testing.T) {
	spans := []toolSpan{
		groundAgentTestSpan("e1", "a", "早班9时开始。", 1, true),
		groundAgentTestSpan("e2", "b", "晚班16时开始。值班期间不得离岗。", 7, true),
	}
	const draft = `{"claims":[{"text":"早班9时开始。","evidence":["e1"]},{"text":"晚班16时开始。","evidence":["e2"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(Answer{}, draft, spans)
	require.NoError(t, err)
	require.True(t, needsAnswerReview(snapshots))
	require.NotContains(t, answerReviewPrompt(snapshots[1]), "[1]")
	combined, ok := supplementAnswer(draft, `{"claims":[{"text":"值班期间不得离岗。","evidence":["e2"]}],"missing":[]}`)
	require.True(t, ok)
	checked, err := groundAgentAnswer(Answer{}, combined, spans)
	require.NoError(t, err)
	require.Len(t, checked, 3)
	require.Contains(t, checked[2].GeneratedAnswer, "值班期间不得离岗。")
	// Some providers repeat the draft around the additional sentence.
	repeated := `{"claims":[
		{"text":"早班9时开始","evidence":["e1"]},
		{"text":"晚班16时开始。","evidence":["e2"]},
		{"limit":"是否适用节假日","evidence":["e1"]},
		{"text":"值班期间不得离岗。","evidence":["e2"]},
		{"text":"值班期间不得离岗。","evidence":["e2"]}
	],"missing":["节假日"]}`
	merged, ok := supplementAnswer(draft, repeated)
	require.True(t, ok)
	require.JSONEq(t, combined, merged)
	for _, bad := range []string{
		`{"claims":[{"text":"值班期间可以离岗。","evidence":["e2"]}],"missing":[]}`,
		`{"claims":[{"text":"值班期间不得离岗。","evidence":["e3"]}],"missing":[]}`,
	} {
		combined, ok = supplementAnswer(draft, bad)
		require.True(t, ok)
		_, err = groundAgentAnswer(Answer{}, combined, spans)
		require.Error(t, err)
	}
	for _, empty := range []string{
		`{"claims":[],"missing":[]}`, draft,
		`{"claims":[{"limit":"可以离岗","evidence":["e2"]}],"missing":[]}`,
	} {
		_, ok = supplementAnswer(draft, empty)
		require.False(t, ok)
	}
	snapshots[1].Documents[0].Readable = false
	require.False(t, needsAnswerReview(snapshots))
}

func TestAgentAnswerEmptyScopeSkipsModel(t *testing.T) {
	f, actor, executor, client := newAgentAnswerTest(t)
	ctx := retrievalWebContext(t, actor, actor.TenantID)
	question := sampleAgentQuestion("empty-scope")
	question.Scope = SpaceDepartment
	answer, err := executor.run(ctx, actor, question, nil)
	require.NoError(t, err)
	require.Equal(t, "none", answer.Outcome)
	require.Equal(t, 0, client.streamCount())
	attempts, err := AgentToolAttempts(f.db, actor, question.RequestID)
	require.NoError(t, err)
	require.Len(t, attempts, 1)
	require.Equal(t, listKnowledgeBases, attempts[0].Tool)
	require.Equal(t, "empty", attempts[0].Status)
}

func TestAgentAnswerTableNotes(t *testing.T) {
	const (
		docID = "doc-table-note"
		fact  = "培训初级服务人员并安排现场实习"
		note  = "拟培训或引进初级服务人员并安排现场实习，学员接受岗位辅导。"
	)
	table := groundAgentTestSpan("e-table", docID, "|对象|安排|\n|---|---|\n|新员工|"+fact+"|", 0, true)
	table.Citation.ChunkID, table.Citation.ChunkIndex = "chunk-table", 1
	body := groundAgentTestSpan("e-note", docID, "## "+fact+"\n财务报销按月度结算。"+note, 100, true)
	body.Citation.ChunkID, body.Citation.ChunkIndex = "chunk-note", 2
	old := groundAgentTestSpan("e-old", docID, note, 100, true)
	old.Source.Revision, old.Citation.ChunkID, old.Citation.ChunkIndex = 1, "chunk-note", 2
	other := groundAgentTestSpan("e-other", "doc-other", note, 100, true)
	other.Citation.ChunkID, other.Citation.ChunkIndex = "chunk-note", 2
	searchOnly := groundAgentTestSpan("e-search", docID, note, 100, false)
	searchOnly.Action = "search_knowledge"
	searchOnly.Citation.ChunkID, searchOnly.Citation.ChunkIndex = "chunk-note", 2
	title := groundAgentTestSpan("e-title", docID, "财务报销按月度结算。", 200, true)
	title.Source.Title = note
	title.Citation.ChunkID, title.Citation.ChunkIndex = "chunk-title", 3
	unrelated := groundAgentTestSpan("e-unrelated", docID, "财务报销按月度结算。", 220, true)
	unrelated.Citation.ChunkID, unrelated.Citation.ChunkIndex = "chunk-unrelated", 4
	spans := []toolSpan{table, old, other, searchOnly, title, unrelated, body}
	raw := `{"claims":[{"text":"` + fact + `。","evidence":["e-table"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(Answer{Question: "如何培训初级服务人员？"}, raw, spans)
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Len(t, snapshots[0].Citations, 1)
	require.Equal(t, []answerTableNote{{Text: note, Evidence: "e-note"}}, answerReviewNotes(snapshots[0], spans))
}

func TestAgentAnswerReviewNotes(t *testing.T) {
	const docID = "doc-review-note"
	first := groundAgentTestSpan("e-first", docID, "预约办理需要提前联系。", 0, true)
	second := groundAgentTestSpan("e-second", docID, "抵达站点后由专人复查证件。会议室每日开放。", 50, true)
	spans := []toolSpan{first, second}
	draft := `{"claims":[{"text":"预约办理需要提前联系。","evidence":["e-first"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(Answer{Question: "‘预约办理/抵达复查’分别怎么执行？"}, draft, spans)
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Len(t, snapshots[0].Documents, 1)
	require.True(t, snapshots[0].Documents[0].Readable)
	require.True(t, needsAnswerReview(snapshots))
	require.Equal(t, []answerTableNote{{Text: "抵达站点后由专人复查证件。", Evidence: "e-second"}}, answerReviewNotes(snapshots[0], spans))

	fact := groundAgentTestSpan("e-fact", docID, "档案借阅实行登记制度。", 100, true)
	fee := groundAgentTestSpan("e-fee", docID, "工单金额须依照维保费率折算。", 200, true)
	spans = []toolSpan{fact, fee}
	draft = `{"claims":[{"limit":"核定维保费率","evidence":["e-fact"]},{"text":"档案借阅实行登记制度。","evidence":["e-fact"]}],"missing":[]}`
	snapshots, err = groundAgentAnswer(Answer{Question: "是否披露核定维保费率？"}, draft, spans)
	require.NoError(t, err)
	require.Len(t, snapshots, 2)
	require.Len(t, snapshots[1].Documents, 1)
	require.True(t, snapshots[1].Documents[0].Readable)
	require.Equal(t, []answerTableNote{{Text: "工单金额须依照维保费率折算。", Evidence: "e-fee"}}, answerReviewNotes(snapshots[1], spans))
}

func TestAgentAnswerCorrectionPreservesLimits(t *testing.T) {
	const (
		firstLimit  = "核验合成甲条件是否满足"
		wrongNumber = "98765"
		wrongText   = "合成丙指标为98765元。"
		secondLimit = "核验合成乙条件是否满足"
	)
	raw := fmt.Sprintf(`{"claims":[{"limit":%q,"evidence":["e1"]},{"text":%q,"evidence":["e1"]},{"limit":%q,"evidence":["e1"]}],"missing":[]}`, firstLimit, wrongText, secondLimit)
	spans := []toolSpan{groundAgentTestSpan("e1", "synthetic-limit", "合成资料记载基准值为12项。", 0, true)}
	_, err := groundAgentAnswer(Answer{Question: "请核对合成指标。"}, raw, spans)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsupported number")
	prompt := answerCorrectionPrompt("请核对合成指标。", raw, err, spans)
	require.Contains(t, prompt, "2 项")
	for _, leaked := range []string{wrongNumber, wrongText, firstLimit, secondLimit} {
		require.NotContains(t, prompt, leaked)
	}
}

func TestAgentAnswerReviewForeignTerms(t *testing.T) {
	const (
		limit = "CSV 和 PDF 的总页数"
		prose = "系统提供 CSV、PDF 格式材料。"
	)
	spans := []toolSpan{
		groundAgentTestSpan("e1", "formats", "合成平台累计办理业务12次。", 0, true),
		groundAgentTestSpan("e2", "formats", prose, 50, true),
		groundAgentTestSpan("e3", "formats", "服务中心于2025年度迁址。", 100, true),
	}
	draft := `{"claims":[{"text":"合成平台累计办理业务12次。","evidence":["e1"]},{"limit":"` + limit + `","evidence":["e1"]}],"missing":[]}`
	snapshots, err := groundAgentAnswer(Answer{Question: "2025 年是否披露 CSV 和 PDF 的总页数？"}, draft, spans)
	require.NoError(t, err)
	require.Len(t, snapshots, 2)
	notes := answerReviewNotes(snapshots[1], spans)
	require.Equal(t, []answerTableNote{{Text: prose, Evidence: "e2"}}, notes)
	prompt := answerReviewPrompt(snapshots[1], notes...)
	require.Contains(t, prompt, "提及")
	require.Contains(t, prompt, "用途")
	require.Contains(t, prompt, limit)
	require.Contains(t, prompt, prose)
	require.Contains(t, prompt, "e2")
}

func TestAgentAnswerCorrectionNotes(t *testing.T) {
	const (
		docID    = "doc-vehicle-handover"
		revision = 4
		question = "车辆交接时应当核对哪些内容？"
		detail   = "车辆交接时核对车牌并登记车况，也可查验保险凭证并清点随车工具。"
	)
	table := groundAgentTestSpan(
		"e-table",
		docID,
		"|业务环节|办理要点|\n|---|---|\n|车辆交接|核对车牌并登记车况|",
		0,
		true,
	)
	table.Source.Revision = revision
	body := groundAgentTestSpan("e-body", docID, detail, 100, true)
	body.Source.Revision = revision
	otherDocument := groundAgentTestSpan("e-other-document", "doc-other", detail, 100, true)
	otherDocument.Source.Revision = revision
	stale := groundAgentTestSpan("e-stale", docID, detail, 100, true)
	stale.Source.Revision = revision - 1
	searchOnly := groundAgentTestSpan("e-search-only", docID, detail, 100, false)
	searchOnly.Source.Revision = revision
	searchOnly.Action = "search_knowledge"
	unrelatedTable := groundAgentTestSpan(
		"e-unrelated-table",
		docID,
		"|业务环节|办理要点|\n|---|---|\n|单据归档|核对材料并登记编号|",
		200,
		true,
	)
	unrelatedTable.Source.Revision = revision
	unrelatedBody := groundAgentTestSpan(
		"e-unrelated-body",
		docID,
		"单据归档时核对材料并登记编号，也可补录附件并归档备查。",
		300,
		true,
	)
	unrelatedBody.Source.Revision = revision

	spans := []toolSpan{
		otherDocument,
		stale,
		searchOnly,
		unrelatedTable,
		unrelatedBody,
		table,
		body,
	}
	require.Equal(
		t,
		[]answerTableNote{{Text: detail, Evidence: body.ID}},
		answerCorrectionNotes(question, []string{table.ID}, spans),
	)
	for _, evidence := range [][]string{
		{unrelatedTable.ID},
		{otherDocument.ID},
		{"e-unknown"},
	} {
		require.Empty(t, answerCorrectionNotes(question, evidence, spans))
	}
}

func TestAgentAnswerDiscardsBrokenStreamAndAllowsFreshRetry(t *testing.T) {
	f, actor, executor, client := newAgentAnswerTest(t)
	ctx := retrievalWebContext(t, actor, actor.TenantID)
	normal := client.streamFn
	client.streamFn = func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
		return qaRunnerSend(ctx, send,
			types.StreamResponse{Content: "unverified draft"},
			types.StreamResponse{ResponseType: types.ResponseTypeError, Content: "private upstream diagnostic", Done: true},
		)
	}
	var events []AnswerEvent
	answer, err := executor.run(ctx, actor, sampleAgentQuestion("failed-model"), func(event AnswerEvent) error {
		events = append(events, event)
		return nil
	})
	require.ErrorIs(t, err, ErrUnavailable)
	require.Empty(t, answer.GeneratedAnswer)
	require.NotEmpty(t, events)
	last := events[len(events)-1]
	require.Equal(t, AgentDeliveryInterrupted, last.Kind)
	require.Contains(t, last.Message, "模型")
	require.NotContains(t, fmt.Sprint(events), "private upstream")
	require.NotContains(t, fmt.Sprint(events), "unverified")
	for _, event := range events {
		require.Nil(t, event.Answer)
	}
	history, err := f.svc.answerHistory(ctx, actor, "")
	require.NoError(t, err)
	require.Empty(t, history)
	client.streamFn = normal
	answer, err = executor.run(ctx, actor, sampleAgentQuestion("fresh-retry"), nil)
	require.NoError(t, err)
	require.Contains(t, answer.GeneratedAnswer, "登记日为2026年6月2日。")
	require.NotEmpty(t, answer.Citations)
}
