package bankspace

import (
	"context"
	"slices"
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
		hits, titles, checks := s.retrieve(deadline, libs, &answer)
		if err := s.selectEvidence(ctx, actor, &answer, hits, titles, checks); err != nil {
			return Answer{}, err
		}
	}
	answer.resolveOutcome()
	if answer.Outcome == "answer" {
		s.generateAnswer(ctx, actor, &answer)
	}
	if err := s.saveAnswer(ctx, actor, answer); err != nil {
		return Answer{}, ErrUnavailable
	}
	answer.Retrieved = nil
	return answer, nil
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

func (s *Service) retrieve(ctx context.Context, libs map[string]searchLibrary, answer *Answer) ([]*types.SearchResult, []*types.Knowledge, []*types.SearchResult) {
	scopes := make([]types.KnowledgeSearchScope, 0, len(libs))
	ids := make([]string, 0, len(libs))
	for id, library := range libs {
		ids = append(ids, id)
		scopes = append(scopes, types.KnowledgeSearchScope{TenantID: library.TenantID, KBID: id})
	}
	topic := questionTopic(answer.Question)
	parts := evidenceQuestions(answer.Question)
	if len(parts) > 0 && parts[0].field != "" &&
		utf8.RuneCountInString(parts[0].subject) >= 2 && !slices.ContainsFunc(parts, func(part evidenceQuestion) bool {
		return part.subject != parts[0].subject
	}) {
		topic = parts[0].subject
	}
	if len(parts) > 0 && parts[0].scope != "" {
		topic = parts[0].scope
	}
	if topic == "" {
		return nil, nil, nil
	}
	titles, _, _, err := s.search.documents.SearchKnowledgeForScopes(ctx, scopes, topic, 0, 10, nil)
	if err != nil {
		answer.Partial = true
		titles = nil
	}
	var bases []types.KnowledgeBase
	if err := s.db.WithContext(ctx).Select("id, embedding_model_id").Where("id IN ?", ids).Order("id").Find(&bases).Error; err != nil {
		answer.Partial = true
		return nil, titles, nil
	}
	groups := make(map[string][]string)
	for _, base := range bases {
		groups[base.EmbeddingModelID] = append(groups[base.EmbeddingModelID], base.ID)
	}
	queries := []string{answer.Question}
	if len(parts) > 1 {
		for _, part := range parts {
			if utf8.RuneCountInString(part.subject) < 2 || slices.Contains(queries, part.subject) {
				continue
			}
			queries = append(queries, part.subject)
			if len(queries) == 4 {
				break
			}
		}
		if len(queries) == 2 {
			queries = queries[:1]
		}
	}
	settings, err := s.retrievalSettings(ctx)
	if err != nil {
		answer.Partial = true
		return nil, titles, nil
	}
	answer.Retrieval = &settings
	var hits, checks []*types.SearchResult
	var rankID, rankSource string
	var policy modelPolicy
	effective := settings
	if s.models != nil && settings.Rerank {
		policy, err = s.readPolicy(ctx)
		if err != nil {
			answer.Partial = true
			return nil, titles, nil
		}
		if id := policy.Defaults.Rerank; id != "" {
			model, err := s.models.GetModelByID(ctx, id)
			if err != nil || model == nil || !model.IsBuiltin || model.Type != types.ModelTypeRerank || model.Status != types.ModelStatusActive {
				effective.Rerank = false
				answer.recordRerank(types.RerankOutcomeModelUnavailable)
			}
		}
	}
	verified := true
	for modelID, group := range groups {
		if modelID == "" && settings.Mode == "vector" {
			continue
		}
		for _, query := range queries {
			if ctx.Err() != nil {
				answer.Partial = true
				break
			}
			params := effective.params(query, group, modelID, policy.Defaults.Rerank)
			result, err := s.search.libraries.HybridSearchWithRerank(ctx, group[0], params)
			if err != nil || result == nil {
				answer.Partial = true
				continue
			}
			if diagnostics := result.Meta.Rerank; diagnostics != nil {
				previous := answer.RerankOutcome
				answer.recordRerank(diagnostics.Outcome)
				if previous != answer.RerankOutcome {
					rankID, rankSource = diagnostics.ModelID, diagnostics.ModelSource
				}
			}
			for _, hit := range result.Results {
				if hit != nil && hit.ID != "" && hit.KnowledgeID != "" {
					hits = append(hits, hit)
				}
			}
			diagnostics := result.Meta.Rerank
			if len(result.Results) == 0 {
				continue
			}
			if len(result.Results) >= settings.TopK || diagnostics != nil && diagnostics.CandidateCount > len(result.Results) {
				params.Rerank, params.MatchCount = nil, types.DefaultRetrievalTopK
				candidates, checkErr := s.search.libraries.HybridSearch(ctx, group[0], params)
				if checkErr != nil {
					answer.Partial, verified = true, false
					continue
				}
				for _, hit := range candidates {
					if hit != nil && hit.ID != "" && hit.KnowledgeID != "" {
						checks = append(checks, hit)
					}
				}
			}
		}
	}
	if rankID != "" && s.models != nil {
		if rankID == policy.Defaults.Rerank {
			rankSource = "bank"
		}
		if model, err := s.models.GetModelByID(ctx, rankID); err == nil && model != nil && model.Type == types.ModelTypeRerank {
			selected := modelSlot(model, rankSource)
			answer.RerankModel = &selected
		}
	}
	sort.SliceStable(hits, func(left, right int) bool {
		if hits[left].Score == hits[right].Score {
			return hits[left].ID < hits[right].ID
		}
		return hits[left].Score > hits[right].Score
	})
	if !verified {
		return nil, titles, nil
	}
	return hits, titles, checks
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

func (s *Service) selectEvidence(ctx context.Context, actor Actor, answer *Answer, hits []*types.SearchResult, titles []*types.Knowledge, checks []*types.SearchResult) error {
	var docIDs, chunkIDs []string
	for _, hit := range slices.Concat(hits, checks) {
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
	collectEvidence(answer, hits, titles, docs, chunks, libs, checks...)
	return s.applyAnswerGovernance(ctx, []*Answer{answer}, docs, libs)
}

type evidenceCounts struct {
	recalled, verified, related, quotable, located int
}

type evidenceChoice struct {
	citation Citation
	values   []string
	conflict bool
}

func (choice evidenceChoice) supported(choices []evidenceChoice) bool {
	for index, value := range choice.values {
		if value != "" && choices[index].conflict {
			return false
		}
	}
	return choice.values != nil
}

func collectEvidence(answer *Answer, hits []*types.SearchResult, titles []*types.Knowledge, docs map[string]types.Knowledge,
	chunks map[string]types.Chunk, libs map[string]searchLibrary, checks ...*types.SearchResult,
) evidenceCounts {
	parts := evidenceQuestions(answer.Question)
	choices := make([]evidenceChoice, len(parts))
	stats := evidenceCounts{recalled: len(hits)}
	seen, retrieved := map[string]bool{}, map[string]bool{}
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
	for position, hit := range slices.Concat(hits, checks) {
		checkOnly := position >= len(hits)
		doc, chunk := docs[hit.KnowledgeID], chunks[hit.ID]
		lib, allowed := libs[doc.KnowledgeBaseID]
		if !allowed || lib.TenantID != doc.TenantID || !matchesSource(chunk, doc) ||
			hit.KnowledgeBaseID != doc.KnowledgeBaseID || hit.ContentRevision != chunk.ContentRevision {
			continue
		}
		stats.verified++
		title := firstText(doc.Title, doc.FileName)
		related := relatedParts(parts, title, hit.Content)
		if !checkOnly && !include(doc, related) {
			checkOnly = true
		}
		if !related {
			continue
		}
		stats.related++
		scanEvidence(parts, title, chunk.Content, lib.Level.AtLeast(LevelRead), func(span evidenceSpan) {
			stats.quotable++
			if !strings.Contains(hit.Content, span.proof) {
				return
			}
			stats.located++
			for index, value := range span.values {
				if value == "" {
					continue
				}
				choice := &choices[index]
				if choice.values != nil {
					choice.conflict = choice.conflict || choice.values[index] != value
					continue
				}
				if checkOnly {
					continue
				}
				start := chunk.StartAt + utf8.RuneCountInString(chunk.Content[:span.offset])
				choice.values = span.values
				choice.citation = Citation{DocumentID: doc.ID, ChunkID: chunk.ID, ChunkIndex: chunk.ChunkIndex,
					Revision: chunk.ContentRevision, Start: start, End: start + utf8.RuneCountInString(span.text), Sentence: span.text}
			}
		})
	}
	for _, title := range titles {
		if doc, ok := docs[title.ID]; ok && doc.KnowledgeBaseID == title.KnowledgeBaseID {
			include(doc, true)
		}
	}
	cited := map[string]bool{}
	for index, choice := range choices {
		part := AnswerPart{Field: parts[index].field, Citations: []int{}}
		if choice.supported(choices) && (parts[index].field != "count" ||
			index > 0 && choices[index-1].supported(choices) && choices[index-1].citation.ChunkID == choice.citation.ChunkID) {
			citation := choice.citation
			position := slices.Index(answer.Citations, citation)
			lib := libs[docs[citation.DocumentID].KnowledgeBaseID]
			if position < 0 && len(answer.Citations) < 3 && (!cited[citation.DocumentID] || lib.Level.AtLeast(LevelRead)) {
				position = len(answer.Citations)
				answer.Citations = append(answer.Citations, citation)
				cited[citation.DocumentID] = true
			}
			if position >= 0 {
				part.Citations = append(part.Citations, position)
			}
		}
		if len(parts) > 1 {
			answer.Parts = append(answer.Parts, part)
		}
	}
	return stats
}

func firstText(primary, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}
