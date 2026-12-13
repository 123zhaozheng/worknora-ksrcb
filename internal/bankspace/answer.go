package bankspace

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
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
	Watermarked     bool             `json:"watermarked"`
	Feedback        string           `json:"feedback,omitempty"`
	Classification  string           `json:"classification,omitempty"`
	Unclassified    bool             `json:"unclassified,omitempty"`
	Mixed           bool             `json:"mixed,omitempty"`
	PrintRestricted bool             `json:"print_restricted,omitempty"`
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

func (s *Service) ask(ctx context.Context, actor Actor, input Question) (Answer, error) {
	input.Query = strings.TrimSpace(input.Query)
	if input.Query == "" || utf8.RuneCountInString(input.Query) > 200 {
		return Answer{}, invalid("请输入 1 至 200 个字符的问题")
	}
	switch input.Scope {
	case "all", SpacePersonal, SpaceDepartment, SpacePlaza:
	default:
		return Answer{}, invalid("请选择有效的知识空间")
	}
	answer := Answer{ID: uuid.NewString(), Question: input.Query, Scope: input.Scope, Time: s.now().UTC(),
		Documents: []AnswerDocument{}, Citations: []Citation{}, Outcome: "none"}
	libs, err := s.searchLibraries(ctx, actor, input.Scope)
	if err != nil {
		return Answer{}, err
	}
	if len(libs) > 0 {
		deadline, cancel := context.WithTimeout(types.WithReaderVisibility(ctx), 20*time.Second)
		defer cancel()
		hits, titles := s.retrieve(deadline, libs, &answer)
		if err := s.selectEvidence(ctx, actor, &answer, hits, titles); err != nil {
			return Answer{}, err
		}
	}
	switch {
	case len(answer.Citations) > 0:
		answer.Outcome = "answer"
	case len(answer.Documents) > 0:
		answer.Outcome = "related"
	case answer.Partial:
		answer.Outcome = "unavailable"
	}
	if err := s.saveAnswer(ctx, actor, answer); err != nil {
		return Answer{}, ErrUnavailable
	}
	answer.Retrieved = nil
	return answer, nil
}

func (s *Service) retrieve(ctx context.Context, libs map[string]searchLibrary, answer *Answer) ([]*types.SearchResult, []*types.Knowledge) {
	scopes := make([]types.KnowledgeSearchScope, 0, len(libs))
	ids := make([]string, 0, len(libs))
	for id, library := range libs {
		ids = append(ids, id)
		scopes = append(scopes, types.KnowledgeSearchScope{TenantID: library.TenantID, KBID: id})
	}
	topic := questionTopic(answer.Question)
	if topic == "" {
		return nil, nil
	}
	titles, _, _, err := s.search.documents.SearchKnowledgeForScopes(ctx, scopes, topic, 0, 10, nil)
	if err != nil {
		answer.Partial = true
		titles = nil
	}
	var bases []types.KnowledgeBase
	if err := s.db.WithContext(ctx).Select("id, embedding_model_id").Where("id IN ?", ids).Order("id").Find(&bases).Error; err != nil {
		answer.Partial = true
		return nil, titles
	}
	groups := make(map[string][]string)
	for _, base := range bases {
		groups[base.EmbeddingModelID] = append(groups[base.EmbeddingModelID], base.ID)
	}
	var hits []*types.SearchResult
	for modelID, group := range groups {
		params := types.SearchParams{QueryText: answer.Question, MatchCount: 10, KnowledgeBaseIDs: group,
			SkipContextEnrichment: true, Rerank: &types.RerankOptions{}, DisableVectorMatch: modelID == ""}
		result, err := s.search.libraries.HybridSearchWithRerank(ctx, group[0], params)
		if err != nil || result == nil {
			answer.Partial = true
			continue
		}
		if diagnostics := result.Meta.Rerank; diagnostics != nil {
			switch diagnostics.Outcome {
			case types.RerankOutcomeOK, types.RerankOutcomeNoCandidates:
			default:
				answer.Degraded = true
			}
		}
		for _, hit := range result.Results {
			if hit != nil && hit.ID != "" && hit.KnowledgeID != "" {
				hits = append(hits, hit)
			}
		}
	}
	sort.SliceStable(hits, func(left, right int) bool {
		if hits[left].Score == hits[right].Score {
			return hits[left].ID < hits[right].ID
		}
		return hits[left].Score > hits[right].Score
	})
	return hits, titles
}

func (s *Service) currentSources(ctx context.Context, docIDs, chunkIDs []string) (map[string]types.Knowledge, map[string]types.Chunk, error) {
	docs := make(map[string]types.Knowledge)
	chunks := make(map[string]types.Chunk)
	db := s.db.WithContext(ctx)
	if len(docIDs) > 0 {
		var rows []types.Knowledge
		predicate, values := types.ReaderDocumentSQL("", types.BankDay(s.now()))
		err := db.Select("id, tenant_id, knowledge_base_id, title, file_name, updated_at, created_at, custom_metadata, valid_through, document_revision, document_details").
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

func (s *Service) selectEvidence(ctx context.Context, actor Actor, answer *Answer, hits []*types.SearchResult, titles []*types.Knowledge) error {
	var docIDs, chunkIDs []string
	for _, hit := range hits {
		docIDs = append(docIDs, hit.KnowledgeID)
		chunkIDs = append(chunkIDs, hit.ID)
	}
	for _, title := range titles {
		docIDs = append(docIDs, title.ID)
	}
	docs, chunks, err := s.currentSources(ctx, docIDs, chunkIDs)
	if err != nil {
		return err
	}
	libs, err := s.searchLibraries(ctx, actor, answer.Scope)
	if err != nil {
		return err
	}
	seen, cited, retrieved := map[string]bool{}, map[string]bool{}, map[string]bool{}
	include := func(doc types.Knowledge, related bool) bool {
		lib, ok := libs[doc.KnowledgeBaseID]
		if !ok || lib.TenantID != doc.TenantID {
			return false
		}
		details := doc.DocumentDetails
		source := AnswerDocument{ID: doc.ID, KBID: lib.ID, Library: lib.Name,
			Title: excerptText(firstText(doc.Title, doc.FileName), 200), UpdatedAt: doc.UpdatedAt, Revision: doc.DocumentRevision,
			Department: firstText(details.Issuer, lib.department), Version: details.Version, Number: details.Number,
			Readable: lib.Level.AtLeast(LevelRead)}
		if !retrieved[doc.ID] && len(answer.Retrieved) < 10 {
			answer.Retrieved = append(answer.Retrieved, source)
			retrieved[doc.ID] = true
		}
		if !related || seen[doc.ID] || len(answer.Documents) >= 10 {
			return related && seen[doc.ID]
		}
		answer.Documents = append(answer.Documents, source)
		seen[doc.ID] = true
		answer.Watermarked = answer.Watermarked || lib.Watermark
		return true
	}
	for _, hit := range hits {
		doc, chunk := docs[hit.KnowledgeID], chunks[hit.ID]
		if !matchesSource(chunk, doc) || hit.KnowledgeBaseID != doc.KnowledgeBaseID || hit.ContentRevision != chunk.ContentRevision {
			continue
		}
		if !include(doc, relatedText(answer.Question, doc.Title, hit.Content)) || cited[doc.ID] || len(answer.Citations) >= 3 {
			continue
		}
		sentence := quotedEvidence(answer.Question, chunk.Content, libs[doc.KnowledgeBaseID].Level.AtLeast(LevelRead))
		if sentence == "" || !strings.Contains(hit.Content, sentence) {
			continue
		}
		start := chunk.StartAt + utf8.RuneCountInString(chunk.Content[:strings.Index(chunk.Content, sentence)])
		answer.Citations = append(answer.Citations, Citation{DocumentID: doc.ID, ChunkID: chunk.ID, ChunkIndex: chunk.ChunkIndex,
			Revision: chunk.ContentRevision, Start: start, End: start + utf8.RuneCountInString(sentence), Sentence: sentence})
		cited[doc.ID] = true
	}
	for _, title := range titles {
		if doc, ok := docs[title.ID]; ok && doc.KnowledgeBaseID == title.KnowledgeBaseID {
			include(doc, true)
		}
	}
	return s.applyAnswerGovernance(ctx, []*Answer{answer}, docs, libs)
}

func firstText(primary, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}
