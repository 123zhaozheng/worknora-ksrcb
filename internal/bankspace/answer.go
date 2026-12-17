package bankspace

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type searchServices struct {
	libraries interfaces.KnowledgeBaseService
	documents interfaces.KnowledgeService
	audit     func(*gorm.DB) interfaces.AuditLogService
}

type Question struct {
	Query string `json:"query"`
	Scope string `json:"scope"`
}

type AnswerDocument struct {
	ID             string    `json:"id"`
	KBID           string    `json:"kb_id"`
	Title          string    `json:"title"`
	Library        string    `json:"library"`
	Department     string    `json:"department,omitempty"`
	Version        string    `json:"version,omitempty"`
	Number         string    `json:"number,omitempty"`
	Revision       int       `json:"revision"`
	UpdatedAt      time.Time `json:"updated_at"`
	Readable       bool      `json:"readable"`
	Classification *string   `json:"classification,omitempty"`
	Overdue        bool      `json:"overdue,omitempty"`
	ValidThrough   string    `json:"valid_through,omitempty"`
}

type Citation struct {
	DocumentID string `json:"document_id"`
	ChunkID    string `json:"chunk_id"`
	ChunkIndex int    `json:"chunk_index"`
	Revision   int    `json:"revision"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Sentence   string `json:"sentence"`
}

type AnswerPart struct {
	Field     string `json:"field,omitempty"`
	Citations []int  `json:"citations"`
}

type Answer struct {
	ID              string           `json:"id"`
	Question        string           `json:"question"`
	Scope           string           `json:"scope"`
	Time            time.Time        `json:"time"`
	Outcome         string           `json:"outcome"`
	Partial         bool             `json:"partial"`
	Degraded        bool             `json:"degraded"`
	Retrieved       []AnswerDocument `json:"retrieved,omitempty"`
	Documents       []AnswerDocument `json:"documents"`
	Citations       []Citation       `json:"citations"`
	GeneratedAnswer string           `json:"generated_answer,omitempty"`
	Watermarked     bool             `json:"watermarked"`
	Feedback        string           `json:"feedback,omitempty"`
	Classification  string           `json:"classification,omitempty"`
	Unclassified    bool             `json:"unclassified,omitempty"`
	Mixed           bool             `json:"mixed,omitempty"`
	PrintRestricted bool             `json:"print_restricted,omitempty"`

	RerankOutcome types.RerankOutcome `json:"rerank_outcome,omitempty"`
	RerankModel   *ModelSlot          `json:"rerank_model,omitempty"`
	Retrieval     *retrievalPolicy    `json:"retrieval,omitempty"`
	Parts         []AnswerPart        `json:"parts,omitempty"`
}

type searchLibrary struct {
	kbRow
	Access
	department string
}

func (s *Service) searchLibraries(ctx context.Context, actor Actor, scope string) (map[string]searchLibrary, error) {
	db, user, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	entries, decision, err := s.visible(db, user)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]searchLibrary)
	for _, entry := range entries {
		base := entry.kb
		if base.Type != types.KnowledgeBaseTypeDocument || (scope != "all" && !decision.inSpace(base, scope)) {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(base.Name))
		if len(name) >= 4 && strings.Trim(name, "x") == "" {
			continue
		}
		allowed[base.ID] = searchLibrary{base, decision.access(base), decision.depts[base.TenantID].Name}
	}
	return allowed, nil
}

func (answer *Answer) recordRerank(outcome types.RerankOutcome) {
	priority := []types.RerankOutcome{
		types.RerankOutcomeModelError, types.RerankOutcomeModelUnavailable,
		types.RerankOutcomeFallbackTop1, types.RerankOutcomeThresholdDegraded,
		types.RerankOutcomeAllBelowThreshold, types.RerankOutcomeNoModel,
		types.RerankOutcomeOK, types.RerankOutcomeDisabled, types.RerankOutcomeNoCandidates,
	}
	rank := slices.Index(priority, outcome)
	if rank < 0 || answer.RerankOutcome != "" && rank >= slices.Index(priority, answer.RerankOutcome) {
		return
	}
	answer.RerankOutcome = outcome
	answer.Degraded = rank < slices.Index(priority, types.RerankOutcomeNoModel)
}

func (answer *Answer) resolveOutcome() {
	switch {
	case len(answer.Citations) > 0:
		answer.Outcome = "answer"
	case len(answer.Documents) > 0:
		answer.Outcome = "related"
	case answer.Partial || answer.RerankOutcome == types.RerankOutcomeModelError || answer.RerankOutcome == types.RerankOutcomeModelUnavailable:
		answer.Outcome = "unavailable"
	default:
		answer.Outcome = "none"
	}
}

func (s *Service) currentSources(ctx context.Context, docIDs, chunkIDs []string) (map[string]types.Knowledge, map[string]types.Chunk, error) {
	docs := make(map[string]types.Knowledge)
	chunks := make(map[string]types.Chunk)
	db := s.db.WithContext(ctx)
	if len(docIDs) > 0 {
		var rows []types.Knowledge
		predicate, values := types.ReaderDocumentSQL("", types.BankDay(s.now()))
		err := requestPlazaFilter(db, nil).apply(db.Model(&types.Knowledge{}), "knowledges.").Select("id, tenant_id, knowledge_base_id, title, file_name, updated_at, created_at, custom_metadata, valid_through, document_revision, document_details").
			Where("id IN ? AND parse_status = ? AND enable_status = ?", docIDs, types.ParseStatusCompleted, "enabled").
			Where(predicate, values...).Find(&rows).Error
		if err != nil {
			return nil, nil, err
		}
		for _, doc := range rows {
			docs[doc.ID] = doc
		}
	}
	if len(chunkIDs) > 0 {
		var rows []types.Chunk
		err := db.Select("id, knowledge_id, knowledge_base_id, tenant_id, chunk_index, content, content_revision, start_at").
			Where("id IN ? AND is_enabled = ? AND index_status = ? AND chunk_type IN ?", chunkIDs, true,
				"ready", []string{types.ChunkTypeText, types.ChunkTypeParentText}).Find(&rows).Error
		if err != nil {
			return nil, nil, err
		}
		for _, chunk := range rows {
			chunks[chunk.ID] = chunk
		}
	}
	return docs, chunks, nil
}

func matchesSource(chunk types.Chunk, doc types.Knowledge) bool {
	return chunk.ID != "" && chunk.KnowledgeID == doc.ID && chunk.KnowledgeBaseID == doc.KnowledgeBaseID && chunk.TenantID == doc.TenantID
}

func firstText(primary, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}
