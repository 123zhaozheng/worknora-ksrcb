package bankspace

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type answerAudit struct {
	EventID   uint64 `gorm:"primaryKey;autoIncrement:false"`
	RequestID string
	TenantID  uint64
	UserID    string
	Payload   string
	Feedback  string
}

func (answerAudit) TableName() string { return "bank_answer_audits" }

var sensitiveText = regexp.MustCompile(`(?i)(?:[0-9０-９][ 　－-]?){10,}[0-9０-９][xＸ]?|[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`)

func maskSensitiveText(value string) string {
	return sensitiveText.ReplaceAllString(value, "〔已脱敏〕")
}

func maskAnswer(answer Answer) Answer {
	mask := maskSensitiveText
	answer.Question = mask(answer.Question)
	answer.GeneratedAnswer = mask(answer.GeneratedAnswer)
	answer.Documents = append([]AnswerDocument{}, answer.Documents...)
	answer.Retrieved = append([]AnswerDocument{}, answer.Retrieved...)
	answer.Citations = append([]Citation{}, answer.Citations...)
	for _, list := range [][]AnswerDocument{answer.Documents, answer.Retrieved} {
		for index := range list {
			doc := &list[index]
			doc.Title, doc.Library, doc.Department = mask(doc.Title), mask(doc.Library), mask(doc.Department)
			doc.Number, doc.Version = mask(doc.Number), mask(doc.Version)
		}
	}
	for index := range answer.Citations {
		answer.Citations[index].Sentence = mask(answer.Citations[index].Sentence)
	}
	return answer
}

func (s *Service) saveAnswer(ctx context.Context, actor Actor, answer Answer) error {
	outcome := types.AuditOutcomeSuccess
	if answer.Outcome == "unavailable" {
		outcome = types.AuditOutcomeFailed
	} else if answer.Partial {
		outcome = types.AuditOutcomePartial
	}
	event := &types.AuditLog{TenantID: actor.TenantID, ActorUserID: actor.UserID, TargetID: answer.ID,
		Action: "bank.answer", TargetType: "answer", RequestPath: "/api/v1/bank/space/answers",
		RequestMethod: http.MethodPost, Outcome: outcome, CreatedAt: answer.Time}
	payload, err := json.Marshal(maskAnswer(answer))
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *gorm.DB) error {
		audit := s.search.audit(tx)
		search := *event
		search.Action, search.TargetType = "bank.search", "retrieval"
		if err := audit.Log(ctx, &search); err != nil {
			return err
		}
		if err := audit.Log(ctx, event); err != nil {
			return err
		}
		if event.ID == 0 {
			return ErrUnavailable
		}
		return tx.Create(&answerAudit{
			EventID: event.ID, RequestID: answer.ID, TenantID: actor.TenantID, UserID: actor.UserID, Payload: string(payload),
		}).Error
	})
}

func (s *Service) ownAnswers(ctx context.Context, actor Actor) *gorm.DB {
	return s.db.WithContext(ctx).Model(&answerAudit{}).
		Where("tenant_id = ? AND user_id = ?", actor.TenantID, actor.UserID)
}

func (s *Service) answerHistory(ctx context.Context, actor Actor, id string) ([]Answer, error) {
	query := s.ownAnswers(ctx, actor)
	if id != "" {
		query = query.Where("request_id = ?", id)
	}
	var rows []answerAudit
	if err := query.Order("event_id DESC").Limit(20).Find(&rows).Error; err != nil {
		return nil, ErrUnavailable
	}
	libs, err := s.searchLibraries(ctx, actor, "all")
	if err != nil {
		return nil, err
	}
	var answers []Answer
	var docIDs, chunkIDs []string
	for _, row := range rows {
		var answer Answer
		if err := json.Unmarshal([]byte(row.Payload), &answer); err != nil || answer.ID != row.RequestID ||
			(answer.GeneratedAnswer != "" && len(answer.Citations) == 0) {
			return nil, ErrUnavailable
		}
		answer.Feedback = row.Feedback
		answers = append(answers, answer)
		for _, group := range [][]AnswerDocument{answer.Documents, answer.Retrieved} {
			for _, doc := range group {
				docIDs = append(docIDs, doc.ID)
			}
		}
		for _, citation := range answer.Citations {
			chunkIDs = append(chunkIDs, citation.ChunkID)
		}
	}
	docs, chunks, err := s.currentSources(ctx, docIDs, chunkIDs)
	if err != nil {
		return nil, ErrUnavailable
	}
	visible := make([]Answer, 0, len(answers))
nextRecord:
	for _, answer := range answers {
		for _, source := range slices.Concat(answer.Documents, answer.Retrieved) {
			lib, ok := libs[source.KBID]
			doc := docs[source.ID]
			if !ok || doc.KnowledgeBaseID != lib.ID || doc.TenantID != lib.TenantID || source.Revision != doc.DocumentRevision ||
				!source.UpdatedAt.Equal(doc.UpdatedAt) || (source.Readable && !lib.Level.AtLeast(LevelRead)) {
				continue nextRecord
			}
			answer.Watermarked = answer.Watermarked || lib.Watermark
		}
		for _, citation := range answer.Citations {
			chunk := chunks[citation.ChunkID]
			if !matchesSource(chunk, docs[citation.DocumentID]) || chunk.ContentRevision != citation.Revision ||
				!matchesHistoricalCitation(chunk, citation) {
				continue nextRecord
			}
		}
		visible = append(visible, answer)
	}
	records := make([]*Answer, len(visible))
	for index := range visible {
		records[index] = &visible[index]
	}
	if err := s.applyAnswerGovernance(ctx, records, docs, libs); err != nil {
		return nil, ErrUnavailable
	}
	return visible, nil
}

func matchesHistoricalCitation(chunk types.Chunk, citation Citation) bool {
	start, end := citation.Start-chunk.StartAt, citation.End-chunk.StartAt
	text, err := safeToolSpan(chunk.Content, start, end)
	if err != nil || chunk.ChunkIndex != citation.ChunkIndex {
		return false
	}
	// Older answers used a variable-length replacement but stored the original offsets.
	return text == citation.Sentence || maskSensitiveText(string([]rune(chunk.Content)[start:end])) == citation.Sentence
}

func (s *Service) feedback(ctx context.Context, actor Actor, id, value string) error {
	if value != "有帮助" && value != "需改进" {
		return invalid("请选择有效反馈")
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	records, err := s.answerHistory(ctx, actor, id)
	if err != nil {
		return err
	}
	if len(records) != 1 {
		return ErrNotFound
	}
	details, _ := json.Marshal(map[string]string{"feedback": value})
	event := &types.AuditLog{TenantID: actor.TenantID, ActorUserID: actor.UserID, TargetID: id,
		Action: "bank.answer.feedback", TargetType: "answer", RequestMethod: http.MethodPost,
		RequestPath: "/api/v1/bank/space/answers/:id/feedback", Details: details}
	return s.tx(ctx, func(tx *gorm.DB) error {
		if err := s.search.audit(tx).Log(ctx, event); err != nil {
			return ErrUnavailable
		}
		update := tx.Model(&answerAudit{}).Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, id).
			Update("feedback", value)
		if update.Error != nil || update.RowsAffected != 1 {
			return ErrUnavailable
		}
		return nil
	})
}

func (s *Service) RegisterSearch(api *gin.RouterGroup, libraries interfaces.KnowledgeBaseService, documents interfaces.KnowledgeService, forDB func(*gorm.DB) interfaces.AuditLogService, chunks ...interfaces.ChunkService) {
	if libraries == nil || documents == nil || forDB == nil {
		return
	}
	s.search = &searchServices{libraries, documents, forDB}
	executor := &agentExecutor{service: s}
	if len(chunks) > 0 {
		executor.chunks = chunks[0]
	}
	audit := forDB(s.db)
	api.Use(func(c *gin.Context) {
		path := c.FullPath()
		question := (path == "/api/v1/bank/space/answers" || path == "/api/v1/bank/space/answers/stream") && c.Request.Method == http.MethodPost
		if !question && path != "/api/v1/knowledge/search" && path != "/api/v1/knowledge-bases/:id/hybrid-search" {
			c.Next()
			return
		}
		actor, web := WebActor(c.Request.Context())
		c.Next()
		if !web {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
		defer cancel()
		outcome := types.AuditOutcomeSuccess
		action, target := types.AuditAction("bank.search"), "retrieval"
		if c.Writer.Status() >= 400 || len(c.Errors) > 0 || c.GetBool("bank.answer.failed") {
			outcome = types.AuditOutcomeFailed
		}
		if question {
			if outcome == types.AuditOutcomeSuccess {
				return
			}
			action, target = "bank.answer", "answer"
		}
		event := types.AuditLog{TenantID: actor.TenantID, ActorUserID: actor.UserID,
			Action: action, TargetType: target, TargetID: uuid.NewString(),
			RequestPath: path, RequestMethod: c.Request.Method, Outcome: outcome}
		_ = audit.Log(ctx, &event)
		if question {
			event.ID = 0
			event.Action, event.TargetType = "bank.search", "retrieval"
			_ = audit.Log(ctx, &event)
		}
	})
	group := api.Group("/bank/space/answers", requireWeb)
	group.POST("", executor.handler(false))
	group.POST("/stream", executor.handler(true))
	group.GET("", func(c *gin.Context) {
		history, err := s.answerHistory(c.Request.Context(), actorOf(c), "")
		reply(c, history, err)
	})
	group.POST("/:id/feedback", func(c *gin.Context) {
		var body struct {
			Value string `json:"value"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if bind(c, &body) {
			err := s.feedback(c.Request.Context(), actorOf(c), c.Param("id"), body.Value)
			reply(c, body, err)
		}
	})
}

func (executor *agentExecutor) handler(streaming bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input agentQuestion
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			fail(c, invalid("请求参数格式错误"))
			return
		}
		if input.RequestID != "" && uuid.Validate(input.RequestID) != nil {
			fail(c, invalid("请求编号无效"))
			return
		}
		var send answerSink
		if streaming {
			send = func(event AnswerEvent) error {
				data, err := json.Marshal(event)
				if err != nil {
					return err
				}
				if !c.Writer.Written() {
					c.Header("Content-Type", "text/event-stream; charset=utf-8")
					c.Header("Cache-Control", "private, no-store, no-transform")
					c.Header("X-Accel-Buffering", "no")
				}
				if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event.Kind, data); err != nil {
					return err
				}
				c.Writer.Flush()
				return nil
			}
		}
		answer, err := executor.run(c.Request.Context(), actorOf(c), input, send)
		if err != nil && c.Writer.Written() {
			c.Set("bank.answer.failed", true)
			return
		}
		if !streaming || err != nil {
			reply(c, answer, err)
		}
	}
}
