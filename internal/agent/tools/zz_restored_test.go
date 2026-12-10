package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/hibiken/asynq"
)

type stubKnowledgeBaseService struct {
	kb            *types.KnowledgeBase
	results       []*types.SearchResult
	err           error
	getKBPanicIDs map[string]bool
}

func (s *stubKnowledgeBaseService) CreateKnowledgeBase(context.Context, *types.KnowledgeBase) (*types.KnowledgeBase, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) GetKnowledgeBaseByID(context.Context, string) (*types.KnowledgeBase, error) {
	return s.kb, nil
}

func (s *stubKnowledgeBaseService) GetKnowledgeBaseByIDOnly(
	_ context.Context, id string,
) (*types.KnowledgeBase, error) {
	if s.getKBPanicIDs[id] {
		panic("test: knowledge base lookup panicked")
	}
	return s.kb, nil
}

func (s *stubKnowledgeBaseService) GetKnowledgeBasesByIDsOnly(context.Context, []string) ([]*types.KnowledgeBase, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) FillKnowledgeBaseCounts(context.Context, *types.KnowledgeBase) error {
	return nil
}

func (s *stubKnowledgeBaseService) ListKnowledgeBases(context.Context) ([]*types.KnowledgeBase, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) ListKnowledgeBasesByTenantID(context.Context, uint64) ([]*types.KnowledgeBase, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) UpdateKnowledgeBase(
	context.Context,
	string,
	string,
	string,
	*types.KnowledgeBaseConfig,
	*types.VLMConfig,
) (*types.KnowledgeBase, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) DeleteKnowledgeBase(context.Context, string) error {
	return nil
}

func (s *stubKnowledgeBaseService) TogglePinKnowledgeBase(context.Context, string) (*types.KnowledgeBase, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) HybridSearch(context.Context, string, types.SearchParams) ([]*types.SearchResult, error) {
	return s.results, s.err
}

func (s *stubKnowledgeBaseService) HybridSearchWithRerank(
	ctx context.Context, id string, params types.SearchParams,
) (*types.RetrievalResult, error) {
	results, err := s.HybridSearch(ctx, id, params)
	return &types.RetrievalResult{Results: results}, err
}

func (s *stubKnowledgeBaseService) ReadChunkImage(context.Context, *types.SearchResult) ([]byte, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) GetQueryEmbedding(context.Context, string, string) ([]float32, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) ResolveEmbeddingModelKeys(context.Context, []*types.KnowledgeBase) map[string]string {
	return nil
}

func (s *stubKnowledgeBaseService) CopyKnowledgeBase(
	context.Context,
	string,
	string,
) (*types.KnowledgeBase, *types.KnowledgeBase, error) {
	return nil, nil, nil
}

func (s *stubKnowledgeBaseService) DuplicateKnowledgeBase(
	context.Context,
	string,
) (*types.KnowledgeBase, error) {
	return nil, nil
}

func (s *stubKnowledgeBaseService) GetRepository() interfaces.KnowledgeBaseRepository {
	return nil
}

func (s *stubKnowledgeBaseService) ProcessKBDelete(context.Context, *asynq.Task) error {
	return nil
}

type fakeWikiPageService struct {
	interfaces.WikiPageService

	mu            sync.Mutex
	pages         map[string]*types.WikiPage
	searchResults map[string][]*types.WikiPage
	getErrors     map[string]error
	searchErrors  map[string]error
	getCalls      []string
	searchCalls   []string
	searchQueries map[string][]string
}

func (f *fakeWikiPageService) GetPageBySlug(_ context.Context, kbID, slug string) (*types.WikiPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls = append(f.getCalls, wikiPageKey(kbID, slug))
	if err := f.getErrors[wikiPageKey(kbID, slug)]; err != nil {
		return nil, err
	}
	return f.pages[wikiPageKey(kbID, slug)], nil
}

func (f *fakeWikiPageService) SearchPages(_ context.Context, kbID, query string, _ int) ([]*types.WikiPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searchCalls = append(f.searchCalls, kbID)
	if f.searchQueries != nil {
		f.searchQueries[kbID] = append(f.searchQueries[kbID], query)
	}
	if err := f.searchErrors[kbID]; err != nil {
		return nil, err
	}
	return f.searchResults[kbID], nil
}

func (f *fakeWikiPageService) SearchPagesLiteral(
	ctx context.Context, kbID, query string, limit int,
) ([]*types.WikiPage, error) {
	return f.SearchPages(ctx, kbID, query, limit)
}

func (f *fakeWikiPageService) resetCalls() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls = nil
	f.searchCalls = nil
}

func newReadDocumentFixture(chunkCount int) (*ReadDocumentTool, *readDocChunkRepo) {
	doc := &types.Knowledge{
		ID: "doc-1", TenantID: 7, KnowledgeBaseID: "kb-1", Title: "Engine Manual", Type: "file",
		FileName: "manual.pdf", FileType: "pdf", FileSize: 2048, ParseStatus: "completed",
		Description: "How the engine works",
	}
	repo := &readDocChunkRepo{ordered: testDocumentChunks(doc.ID, chunkCount)}
	tool := NewReadDocumentTool(
		&readDocKnowledgeService{docs: map[string]*types.Knowledge{doc.ID: doc}},
		&readDocChunkService{repo: repo},
		types.SearchTargets{{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-1", TenantID: 7}},
	)
	return tool, repo
}

func chunkIDsFromData(t *testing.T, data map[string]interface{}) []string {
	t.Helper()
	rows, ok := data["chunks"].([]map[string]interface{})
	if !ok {
		t.Fatalf("chunks payload = %#v", data["chunks"])
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, fmt.Sprint(r["chunk_id"]))
	}
	return ids
}

type readDocChunkRepo struct {
	interfaces.ChunkRepository
	ordered  []*types.Chunk // document order
	listErr  error
	requests []types.Pagination
}

func (r *readDocChunkRepo) ListPagedChunksByKnowledgeID(
	_ context.Context, _ uint64, _ string, page *types.Pagination, _ []types.ChunkType,
	_ []string, _ string, _ string, _ string, _ string, _ *bool,
) ([]*types.Chunk, int64, error) {
	if r.listErr != nil {
		return nil, 0, r.listErr
	}
	r.requests = append(r.requests, *page)
	start := (page.Page - 1) * page.PageSize
	end := start + page.PageSize
	total := int64(len(r.ordered))
	if start >= len(r.ordered) {
		return nil, total, nil
	}
	if end > len(r.ordered) {
		end = len(r.ordered)
	}
	out := make([]*types.Chunk, end-start)
	copy(out, r.ordered[start:end])
	return out, total, nil
}

func (r *readDocChunkRepo) ListChunksByParentIDs(context.Context, uint64, []string) ([]*types.Chunk, error) {
	return nil, nil
}

func (r *readDocChunkRepo) ListChunkNeighbors(
	_ context.Context, _ uint64, _ string, chunkIndex, before, after int, _ []types.ChunkType,
) ([]*types.Chunk, error) {
	var preceding, following []*types.Chunk
	for _, c := range r.ordered {
		switch {
		case c.ChunkIndex < chunkIndex:
			preceding = append(preceding, c)
		case c.ChunkIndex > chunkIndex && len(following) < after:
			following = append(following, c)
		}
	}
	if len(preceding) > before {
		preceding = preceding[len(preceding)-before:]
	}
	return append(preceding, following...), nil
}

func wikiPageKey(kbID, slug string) string {
	return kbID + "\x00" + slug
}

func testDocumentChunks(knowledgeID string, n int) []*types.Chunk {
	chunks := make([]*types.Chunk, 0, n)
	for i := 0; i < n; i++ {
		chunks = append(chunks, &types.Chunk{
			ID: fmt.Sprintf("chunk-%d", i), TenantID: 7, KnowledgeID: knowledgeID, KnowledgeBaseID: "kb-1",
			ChunkIndex: i, ChunkType: types.ChunkTypeText, IsEnabled: true,
			Content: fmt.Sprintf("Section %d body. %s", i, engineSentence(i == 4 || i == 9)),
		})
	}
	return chunks
}

type readDocKnowledgeService struct {
	interfaces.KnowledgeService
	docs        map[string]*types.Knowledge
	pages       map[string]*types.PageResult // keyed by kb id
	tags        map[string][]*types.KnowledgeTag
	listFilters []types.KnowledgeListFilter
}

func (f *readDocKnowledgeService) GetKnowledgeBatch(
	_ context.Context, _ uint64, ids []string,
) ([]*types.Knowledge, error) {
	out := make([]*types.Knowledge, 0, len(ids))
	for _, id := range ids {
		if k, ok := f.docs[id]; ok {
			out = append(out, k)
		}
	}
	return out, nil
}

func (f *readDocKnowledgeService) GetKnowledgeByIDOnly(_ context.Context, id string) (*types.Knowledge, error) {
	if k, ok := f.docs[id]; ok {
		return k, nil
	}
	return nil, errors.New("record not found")
}

func (f *readDocKnowledgeService) GetKnowledgeTags(
	_ context.Context, ids []string,
) (map[string][]*types.KnowledgeTag, error) {
	out := make(map[string][]*types.KnowledgeTag, len(ids))
	for _, id := range ids {
		if tags, ok := f.tags[id]; ok {
			out[id] = tags
		}
	}
	return out, nil
}

func (f *readDocKnowledgeService) ListPagedKnowledgeByKnowledgeBaseID(
	_ context.Context, kbID string, page *types.Pagination, filter types.KnowledgeListFilter,
) (*types.PageResult, error) {
	f.listFilters = append(f.listFilters, filter)
	result, ok := f.pages[kbID]
	if !ok {
		return &types.PageResult{Page: page.Page, PageSize: page.PageSize, Data: []*types.Knowledge{}}, nil
	}
	rows, _ := result.Data.([]*types.Knowledge)
	if len(filter.TagIDs) > 0 {
		wanted := make(map[string]bool, len(filter.TagIDs))
		for _, id := range filter.TagIDs {
			wanted[id] = true
		}
		tagged := make([]*types.Knowledge, 0, len(rows))
		for _, k := range rows {
			for _, tag := range f.tags[k.ID] {
				if wanted[tag.ID] {
					tagged = append(tagged, k)
					break
				}
			}
		}
		rows = tagged
	}
	if filter.Keyword != "" {
		filtered := make([]*types.Knowledge, 0, len(rows))
		for _, k := range rows {
			if strings.Contains(strings.ToLower(k.Title), strings.ToLower(filter.Keyword)) {
				filtered = append(filtered, k)
			}
		}
		rows = filtered
	}
	total := int64(len(rows))
	start := (page.Page - 1) * page.PageSize
	if start > len(rows) {
		start = len(rows)
	}
	end := start + page.PageSize
	if end > len(rows) {
		end = len(rows)
	}
	return &types.PageResult{Total: total, Page: page.Page, PageSize: page.PageSize, Data: rows[start:end]}, nil
}

type readDocChunkService struct {
	interfaces.ChunkService
	repo *readDocChunkRepo
}

func (s *readDocChunkService) GetChunkByIDOnly(_ context.Context, id string) (*types.Chunk, error) {
	for _, c := range s.repo.ordered {
		if c.ID == id {
			return c, nil
		}
	}
	return nil, errors.New("chunk not found")
}

func (s *readDocChunkService) GetRepository() interfaces.ChunkRepository { return s.repo }

func engineSentence(present bool) string {
	if present {
		return "The psionic engine is here."
	}
	return ""
}
