package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
)

// AnswerEvent contains approved output only. The sequence is allocated in
// the same transaction as the durable copy, including for the JSON client.
type AnswerEvent struct {
	RequestID string  `json:"request_id"`
	Seq       int     `json:"seq"`
	Kind      string  `json:"kind"`
	Message   string  `json:"message,omitempty"`
	Answer    *Answer `json:"answer,omitempty"`
}

type answerSink func(AnswerEvent) error

type answerStream struct {
	service  *Service
	actor    Actor
	input    agentQuestion
	send     answerSink
	finished bool
}

func (stream *answerStream) emit(ctx context.Context, kind, message string, answer *Answer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	delivery := AgentDelivery{RequestID: stream.input.RequestID, Kind: kind, Content: message}
	if answer != nil {
		data, err := json.Marshal(answer)
		if err != nil {
			return err
		}
		delivery.Payload = data
	}
	err := stream.service.tx(ctx, func(tx *gorm.DB) error {
		saved, err := AppendAgentDelivery(tx, stream.actor, delivery)
		if err != nil {
			return err
		}
		delivery = saved
		if kind != AgentDeliveryFinal {
			return nil
		}
		// saveAnswer writes both bank.search and bank.answer and links the
		// history record. Its savepoint is part of this single completion commit.
		writer := Service{db: tx, search: stream.service.search}
		if err := writer.saveAnswer(ctx, stream.actor, *answer); err != nil {
			return err
		}
		return FinishAgentRequest(tx, stream.actor, delivery.RequestID, AgentRequestCompleted, delivery.Payload)
	})
	if err != nil {
		return ErrUnavailable
	}
	stream.finished = kind == AgentDeliveryFinal
	if stream.send == nil {
		return nil
	}
	return stream.send(AnswerEvent{RequestID: delivery.RequestID, Seq: delivery.Seq, Kind: kind, Message: message, Answer: answer})
}

// Only fixed, user-safe notices may cross the stream or enter the durable
// delivery log. The JSON client keeps the existing ErrUnavailable contract.
type answerInterruption string

func (n answerInterruption) Error() string { return string(n) }
func (n answerInterruption) Unwrap() error { return ErrUnavailable }

const (
	answerModelUnavailable  answerInterruption = "问答模型暂时无法完成回答，请稍后重试。"
	answerSearchUnavailable answerInterruption = "暂时无法检索知识库，请稍后重试。"
	answerNotGrounded       answerInterruption = "回答未通过原文核验，请换个问法或查阅原文。"
	answerTimedOut          answerInterruption = "回答超时，请稍后重试。"
)

func interruptionMessage(cause error) string {
	var notice answerInterruption
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		return answerTimedOut.Error()
	case errors.As(cause, &notice):
		return notice.Error()
	default:
		return "回答已中断，请重新提问。"
	}
}

func (stream *answerStream) interrupt(cause error) {
	if stream.finished {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	state := AgentRequestFailed
	if errors.Is(cause, context.Canceled) {
		state = AgentRequestCanceled
	}
	delivery := AgentDelivery{RequestID: stream.input.RequestID, Kind: AgentDeliveryInterrupted, Content: interruptionMessage(cause)}
	err := stream.service.tx(ctx, func(tx *gorm.DB) error {
		saved, err := AppendAgentDelivery(tx, stream.actor, delivery)
		if err != nil {
			return err
		}
		delivery = saved
		return FinishAgentRequest(tx, stream.actor, delivery.RequestID, state, nil)
	})
	if err != nil {
		_ = FinishAgentRequest(stream.service.db.WithContext(ctx), stream.actor, delivery.RequestID, state, nil)
		return
	}
	if stream.send != nil && state != AgentRequestCanceled {
		_ = stream.send(AnswerEvent{RequestID: delivery.RequestID, Seq: delivery.Seq, Kind: delivery.Kind, Message: delivery.Content})
	}
}

func governanceSnapshot(final Answer) Answer {
	return Answer{ID: final.ID, Scope: final.Scope, Watermarked: final.Watermarked,
		PrintRestricted: final.PrintRestricted, Classification: final.Classification,
		Mixed: final.Mixed, Unclassified: final.Unclassified, Documents: []AnswerDocument{}, Citations: []Citation{}}
}

// Check the final set before the first segment. A restriction on a later
// source also protects the earlier segments of this answer.
func (stream *answerStream) govern(ctx context.Context, answer *Answer) error {
	s := stream.service
	libs, err := s.searchLibraries(ctx, stream.actor, answer.Scope)
	if err != nil {
		return err
	}
	var ids, blocks []string
	for _, src := range answer.Documents {
		ids = append(ids, src.ID)
	}
	for _, citation := range answer.Citations {
		blocks = append(blocks, citation.ChunkID)
	}
	docs, chunks, err := s.currentSources(ctx, ids, blocks)
	if err != nil {
		return ErrUnavailable
	}
	for _, src := range answer.Documents {
		lib, ok := libs[src.KBID]
		doc := docs[src.ID]
		if !ok || doc.ID != src.ID || doc.TenantID != lib.TenantID || doc.KnowledgeBaseID != src.KBID || doc.DocumentRevision != src.Revision || !doc.UpdatedAt.Equal(src.UpdatedAt) || (src.Readable && !lib.Level.AtLeast(LevelRead)) {
			return ErrForbidden
		}
		answer.Watermarked = answer.Watermarked || lib.Watermark
	}
	for _, citation := range answer.Citations {
		block := chunks[citation.ChunkID]
		if !matchesSource(block, docs[citation.DocumentID]) || block.ContentRevision != citation.Revision || block.ChunkIndex != citation.ChunkIndex {
			return ErrForbidden
		}
		text, err := safeToolSpan(block.Content, citation.Start-block.StartAt, citation.End-block.StartAt)
		if err != nil || text != citation.Sentence {
			return ErrForbidden
		}
	}
	return s.applyAnswerGovernance(ctx, []*Answer{answer}, docs, libs)
}

func copyAnswerPolicy(snapshot *Answer, final Answer) {
	snapshot.Classification, snapshot.Unclassified, snapshot.Mixed = final.Classification, final.Unclassified, final.Mixed
	snapshot.PrintRestricted, snapshot.Watermarked = final.PrintRestricted, final.Watermarked
	snapshot.Documents = slices.Clone(snapshot.Documents)
	for i, src := range snapshot.Documents {
		for _, checked := range final.Documents {
			if src.ID == checked.ID {
				snapshot.Documents[i] = checked
				break
			}
		}
	}
}

func (stream *answerStream) deliver(ctx context.Context, session *ToolSession, snapshots []Answer) (Answer, error) {
	final := maskAnswer(snapshots[len(snapshots)-1])
	if err := session.Verify(ctx); err != nil {
		return Answer{}, err
	}
	if err := stream.govern(ctx, &final); err != nil {
		return Answer{}, err
	}
	policy := governanceSnapshot(final)
	if err := stream.emit(ctx, AgentDeliveryGovernance, "", &policy); err != nil {
		return Answer{}, err
	}
	for _, snapshot := range snapshots {
		if snapshot.GeneratedAnswer == "" {
			continue
		}
		if err := stream.govern(ctx, &final); err != nil {
			return Answer{}, err
		}
		part := maskAnswer(snapshot)
		copyAnswerPolicy(&part, final)
		if err := stream.emit(ctx, AgentDeliverySegment, "", &part); err != nil {
			return Answer{}, err
		}
	}
	if err := session.Verify(ctx); err != nil {
		return Answer{}, err
	}
	if err := stream.govern(ctx, &final); err != nil {
		return Answer{}, err
	}
	if err := stream.emit(ctx, AgentDeliveryFinal, "", &final); err != nil {
		return Answer{}, err
	}
	return final, nil
}

func (stream *answerStream) replay(ctx context.Context, existing AgentRequest) (Answer, error) {
	var final Answer
	if existing.State != AgentRequestCompleted || json.Unmarshal(existing.Result, &final) != nil ||
		final.ID != stream.input.RequestID || final.Question != maskSensitiveText(stream.input.Query) || final.Scope != stream.input.Scope {
		return Answer{}, ErrConflict
	}
	if err := stream.govern(ctx, &final); err != nil {
		return Answer{}, err
	}
	if stream.send == nil {
		return final, nil
	}
	rows, err := AgentDeliveries(stream.service.db.WithContext(ctx), stream.actor, existing.RequestID)
	if err != nil || len(rows) == 0 || rows[len(rows)-1].Kind != AgentDeliveryFinal {
		return Answer{}, ErrUnavailable
	}
	for i, row := range rows {
		if row.Seq != i+1 {
			return Answer{}, ErrUnavailable
		}
		event := AnswerEvent{RequestID: row.RequestID, Seq: row.Seq, Kind: row.Kind, Message: row.Content}
		if len(row.Payload) > 0 {
			if err := stream.govern(ctx, &final); err != nil {
				return Answer{}, err
			}
			var part Answer
			if json.Unmarshal(row.Payload, &part) != nil || part.ID != final.ID {
				return Answer{}, ErrUnavailable
			}
			copyAnswerPolicy(&part, final)
			event.Answer = &part
		}
		if err := stream.send(event); err != nil {
			return Answer{}, err
		}
	}
	return final, nil
}
