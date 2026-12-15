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
	f, _, models := newModelCheckFixture(t)
	require.NoError(t, f.db.AutoMigrate(&answerAudit{}, &types.Chunk{}))
	actor := f.user("qa-reader", false)
	kb := f.kb(actor, "办理事项")
	configureGenerationPolicy(t, f, &models.model, models.model.ID)
	chunks := readDocumentTestAddDocument(t, f, kb, actor.TenantID, "agent-doc", []string{
		"登记日为2026年6月2日。", "确认日为2026年6月9日。",
	})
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
