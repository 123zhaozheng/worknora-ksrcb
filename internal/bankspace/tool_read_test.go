package bankspace

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type readDocumentTestChunkService struct {
	interfaces.ChunkService
	chunks        []*types.Chunk
	tenantHistory []uint64
}

func (s *readDocumentTestChunkService) ListPagedChunksByKnowledgeID(
	ctx context.Context,
	knowledgeID string,
	page *types.Pagination,
	chunkTypes []types.ChunkType,
) (*types.PageResult, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok {
		return nil, fmt.Errorf("missing execution tenant")
	}
	s.tenantHistory = append(s.tenantHistory, tenantID)
	allowed := make(map[string]bool, len(chunkTypes))
	for _, chunkType := range chunkTypes {
		allowed[chunkType] = true
	}
	rows := make([]*types.Chunk, 0, len(s.chunks))
	for _, chunk := range s.chunks {
		if chunk == nil || chunk.TenantID != tenantID || chunk.KnowledgeID != knowledgeID ||
			!allowed[chunk.ChunkType] {
			continue
		}
		rows = append(rows, chunk)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].ChunkIndex < rows[j].ChunkIndex
	})
	offset := page.Offset()
	if offset > len(rows) {
		offset = len(rows)
	}
	end := min(offset+page.Limit(), len(rows))
	data := append([]*types.Chunk(nil), rows[offset:end]...)
	return types.NewPageResult(int64(len(rows)), page, data), nil
}

func readDocumentTestAddDocument(
	t *testing.T,
	f *fixture,
	kbID string,
	tenantID uint64,
	documentID string,
	contents []string,
) []*types.Chunk {
	t.Helper()
	require.NoError(t, f.db.AutoMigrate(&types.Chunk{}))
	document := &types.Knowledge{
		ID:              documentID,
		KnowledgeBaseID: kbID,
		TenantID:        tenantID,
		Title:           "阅读测试材料",
		Type:            "file",
		ParseStatus:     types.ParseStatusCompleted,
		EnableStatus:    "enabled",
		DocumentControl: types.DocumentControl{DocumentRevision: 1},
	}
	require.NoError(t, f.db.Create(document).Error)
	var maxSeqID int64
	require.NoError(t, f.db.Model(&types.Chunk{}).Select("COALESCE(MAX(seq_id), 0)").Scan(&maxSeqID).Error)
	chunks := make([]*types.Chunk, 0, len(contents))
	offset := 0
	for index, content := range contents {
		length := utf8.RuneCountInString(content)
		chunks = append(chunks, &types.Chunk{
			ID:              fmt.Sprintf("%s-c-%04d", documentID, index),
			TenantID:        tenantID,
			KnowledgeBaseID: kbID,
			KnowledgeID:     documentID,
			ChunkType:       types.ChunkTypeText,
			Content:         content,
			IsEnabled:       true,
			IndexStatus:     "ready",
			ContentRevision: 1,
			SeqID:           maxSeqID + int64(index+1),
			ChunkIndex:      index,
			StartAt:         offset,
			EndAt:           offset + length,
		})
		offset += length
	}
	if len(chunks) > 0 {
		require.NoError(t, f.db.CreateInBatches(chunks, 100).Error)
	}
	return chunks
}

func readDocumentTestSession(
	t *testing.T,
	f *fixture,
	actor Actor,
	chunks []*types.Chunk,
) (context.Context, *ToolScope, *readDocumentTestChunkService, *ToolSession) {
	t.Helper()
	ctx := retrievalWebContext(t, actor, actor.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, actor, "all")
	require.NoError(t, err)
	chunkService := &readDocumentTestChunkService{chunks: chunks}
	return ctx, scope, chunkService, NewToolSession(scope, chunkService)
}

func readDocumentTestItem(t *testing.T, result ToolResult, index int) map[string]any {
	t.Helper()
	require.Greater(t, len(result.Items), index)
	item, ok := result.Items[index].(map[string]any)
	require.True(t, ok)
	return item
}

func readDocumentTestText(t *testing.T, item map[string]any) string {
	t.Helper()
	text, ok := item["text"].(string)
	require.True(t, ok)
	return text
}

func TestReadDocumentLongChunkKeepsTableHeaderAndContinues(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "长块资料库")
	header := "| 项目 | 核对结果 |\n| --- | --- |\n"
	row := "| 额度与期限 | 已按材料核对 |\n"
	longContent := header + strings.Repeat(row, 300)
	afterContent := "表格后的说明正文。"
	chunks := readDocumentTestAddDocument(
		t, f, kbID, owner.TenantID, "doc-long", []string{longContent, afterContent},
	)
	ctx, scope, chunkService, session := readDocumentTestSession(t, f, owner, chunks)
	issued, err := scope.IssueHandle(ctx, ToolHandleSpec{
		Kind:             ToolHandleChunk,
		KBID:             kbID,
		DocumentID:       "doc-long",
		ChunkID:          chunks[0].ID,
		DocumentRevision: 1,
		ContentRevision:  1,
	}, 0)
	require.NoError(t, err)

	first := session.readDocument(ctx, readArguments{ID: issued.Token})
	require.Equal(t, "ok", first.Status)
	require.True(t, first.Truncated)
	require.True(t, first.HasMore)
	require.NotEmpty(t, first.NextCursor)
	require.Len(t, first.Items, 1)
	firstItem := readDocumentTestItem(t, first, 0)
	require.Equal(t, readDocumentRoleFocus, firstItem["role"])
	require.Equal(t, 0, firstItem["chunk_index"])
	require.Equal(t, 0, firstItem["start"])
	require.Equal(t, readDocumentMaxRunes, firstItem["end"])
	require.Equal(t, 1, firstItem["version"])
	require.NotEmpty(t, firstItem["evidence_id"])
	require.NotEmpty(t, firstItem["document_id"])
	require.NotEmpty(t, firstItem["chunk_id"])
	require.Equal(t, "阅读测试材料", firstItem["title"])
	firstText := readDocumentTestText(t, firstItem)
	require.Equal(t, string([]rune(longContent)[:readDocumentMaxRunes]), firstText)
	require.True(t, strings.HasPrefix(firstText, header))

	second := session.readDocument(ctx, readArguments{
		ID:     issued.Token,
		Cursor: first.NextCursor,
	})
	require.Equal(t, "ok", second.Status)
	require.False(t, second.HasMore)
	require.Empty(t, second.NextCursor)
	require.False(t, second.Truncated)
	require.Len(t, second.Items, 2)
	continued := readDocumentTestItem(t, second, 0)
	require.Equal(t, readDocumentRoleFocus, continued["role"])
	require.Equal(t, readDocumentMaxRunes, continued["start"])
	require.Equal(t, utf8.RuneCountInString(longContent), continued["end"])
	after := readDocumentTestItem(t, second, 1)
	require.Equal(t, readDocumentRoleContextAfter, after["role"])
	require.Equal(t, afterContent, readDocumentTestText(t, after))
	combined := firstText + readDocumentTestText(t, continued)
	require.Equal(t, longContent, combined)
	require.LessOrEqual(t,
		utf8.RuneCountInString(readDocumentTestText(t, continued))+utf8.RuneCountInString(afterContent),
		readDocumentMaxRunes,
	)
	require.NotEmpty(t, chunkService.tenantHistory)
	for _, tenantID := range chunkService.tenantHistory {
		require.Equal(t, owner.TenantID, tenantID)
	}
}

func TestReadDocumentNeighbourReturnsTableHeaderBeforeDataRow(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "表头资料库")
	header := "| 指标 | 数值 |\n| --- | --- |\n"
	dataRow := "| 审核用时 | 已校准 |\n"
	chunks := readDocumentTestAddDocument(
		t, f, kbID, owner.TenantID, "doc-table", []string{header, dataRow},
	)
	ctx, scope, _, session := readDocumentTestSession(t, f, owner, chunks)
	focus, err := scope.IssueHandle(ctx, ToolHandleSpec{
		Kind:             ToolHandleChunk,
		KBID:             kbID,
		DocumentID:       "doc-table",
		ChunkID:          chunks[1].ID,
		DocumentRevision: 1,
		ContentRevision:  1,
	}, 0)
	require.NoError(t, err)

	result := session.readDocument(ctx, readArguments{ID: focus.Token})
	require.Equal(t, "ok", result.Status)
	require.False(t, result.HasMore)
	require.False(t, result.Truncated)
	require.Len(t, result.Items, 2)
	headerItem := readDocumentTestItem(t, result, 0)
	dataItem := readDocumentTestItem(t, result, 1)
	require.Equal(t, readDocumentRoleContextBefore, headerItem["role"])
	require.Equal(t, readDocumentRoleFocus, dataItem["role"])
	require.Equal(t, header, readDocumentTestText(t, headerItem))
	require.Equal(t, dataRow, readDocumentTestText(t, dataItem))
	require.Equal(t, 0, headerItem["chunk_index"])
	require.Equal(t, 1, dataItem["chunk_index"])
}

func TestReadDocumentListsBeyondFiveHundredAndReadsNeighbours(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "长文档库")
	contents := make([]string, 600)
	for index := range contents {
		contents[index] = fmt.Sprintf("第%03d段正文。", index)
	}
	chunks := readDocumentTestAddDocument(t, f, kbID, owner.TenantID, "doc-many", contents)
	ctx, scope, _, session := readDocumentTestSession(t, f, owner, chunks)
	docHandle, err := scope.IssueHandle(ctx, ToolHandleSpec{
		Kind:             ToolHandleDocument,
		KBID:             kbID,
		DocumentID:       "doc-many",
		DocumentRevision: 1,
	}, 0)
	require.NoError(t, err)

	firstPage := session.readDocument(ctx, readArguments{ID: docHandle.Token})
	require.Equal(t, "ok", firstPage.Status)
	require.False(t, firstPage.Truncated)
	require.True(t, firstPage.HasMore)
	require.NotEmpty(t, firstPage.NextCursor)
	require.Len(t, firstPage.Items, readDocumentMaxChunks)
	for index := 0; index < readDocumentMaxChunks; index++ {
		item := readDocumentTestItem(t, firstPage, index)
		require.Equal(t, readDocumentRolePage, item["role"])
		require.Equal(t, index, item["chunk_index"])
		require.Equal(t, contents[index], readDocumentTestText(t, item))
	}

	aroundCursor := 2
	focusHandle, err := scope.IssueHandle(ctx, ToolHandleSpec{
		Kind:             ToolHandleChunk,
		KBID:             kbID,
		DocumentID:       "doc-many",
		ChunkID:          chunks[550].ID,
		DocumentRevision: 1,
		ContentRevision:  1,
	}, 0)
	require.NoError(t, err)
	neighbours := session.readDocument(ctx, readArguments{
		ID:      focusHandle.Token,
		Context: &aroundCursor,
	})
	require.Equal(t, "ok", neighbours.Status)
	require.False(t, neighbours.Truncated)
	require.False(t, neighbours.HasMore)
	require.Len(t, neighbours.Items, readDocumentMaxChunks)
	for offset, expectedIndex := range []int{548, 549, 550, 551, 552} {
		item := readDocumentTestItem(t, neighbours, offset)
		require.Equal(t, expectedIndex, item["chunk_index"])
		require.Equal(t, contents[expectedIndex], readDocumentTestText(t, item))
		expectedRole := readDocumentRoleContextBefore
		if expectedIndex == 550 {
			expectedRole = readDocumentRoleFocus
		} else if expectedIndex > 550 {
			expectedRole = readDocumentRoleContextAfter
		}
		require.Equal(t, expectedRole, item["role"])
	}

	defaultCursor := 1
	later, err := session.cursor(ctx, &readDocumentCursorState{
		Kind:                readDocumentCursorKind,
		Version:             readDocumentCursorVersion,
		Target:              readDocumentTargetDocument,
		View:                readDocumentViewText,
		Context:             defaultCursor,
		KBID:                kbID,
		DocumentID:          "doc-many",
		DocumentRevision:    1,
		NextOrdinal:         550,
		NextChunkID:         chunks[550].ID,
		NextContentRevision: chunks[550].ContentRevision,
		Deadline:            readDocumentCursorDeadline(ctx, session.scope.service).Format(time.RFC3339Nano),
	})
	require.NoError(t, err)
	continued := session.readDocument(ctx, readArguments{
		ID:      docHandle.Token,
		Context: &defaultCursor,
		Cursor:  later,
		View:    readDocumentViewText,
	})
	require.Equal(t, "ok", continued.Status)
	require.True(t, continued.HasMore)
	require.NotEmpty(t, continued.NextCursor)
	require.False(t, continued.Truncated)
	require.Len(t, continued.Items, readDocumentMaxChunks)
	for offset, expectedIndex := range []int{550, 551, 552, 553, 554} {
		item := readDocumentTestItem(t, continued, offset)
		require.Equal(t, expectedIndex, item["chunk_index"])
		require.Equal(t, contents[expectedIndex], readDocumentTestText(t, item))
	}
	repeated := session.readDocument(ctx, readArguments{
		ID:      docHandle.Token,
		Context: &defaultCursor,
		Cursor:  later,
		View:    readDocumentViewText,
	})
	require.Equal(t, continued.Status, repeated.Status)
	require.Equal(t, continued.HasMore, repeated.HasMore)
	require.Equal(t, continued.Truncated, repeated.Truncated)
	require.Len(t, repeated.Items, len(continued.Items))
	for offset := range repeated.Items {
		firstItem := readDocumentTestItem(t, continued, offset)
		secondItem := readDocumentTestItem(t, repeated, offset)
		require.Equal(t, firstItem["chunk_index"], secondItem["chunk_index"])
		require.Equal(t, readDocumentTestText(t, firstItem), readDocumentTestText(t, secondItem))
	}
}

func TestReadDocumentUsesDocumentTenantAndRejectsSearchOnly(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	reader := f.user("reader", false)
	searchOnly := f.user("searchonly", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "跨租户资料库")
	f.grant(kbID, owner, SubjectUser, reader.UserID, LevelRead, false, false)
	f.grant(kbID, owner, SubjectUser, searchOnly.UserID, LevelSearchOnly, false, false)
	contents := make([]string, 6)
	for index := range contents {
		contents[index] = fmt.Sprintf("跨租户正文%02d。", index)
	}
	chunks := readDocumentTestAddDocument(t, f, kbID, owner.TenantID, "doc-foreign", contents)

	readerCtx, readerScope, chunkService, readerSession := readDocumentTestSession(t, f, reader, chunks)
	docHandle, err := readerScope.IssueHandle(readerCtx, ToolHandleSpec{
		Kind:             ToolHandleDocument,
		KBID:             kbID,
		DocumentID:       "doc-foreign",
		DocumentRevision: 1,
	}, 0)
	require.NoError(t, err)
	result := readerSession.readDocument(readerCtx, readArguments{ID: docHandle.Token})
	require.Equal(t, "ok", result.Status)
	require.Len(t, result.Items, readDocumentMaxChunks)
	require.NotEmpty(t, chunkService.tenantHistory)
	for _, tenantID := range chunkService.tenantHistory {
		require.Equal(t, owner.TenantID, tenantID)
		require.NotEqual(t, reader.TenantID, tenantID)
	}

	searchCtx, searchScope, _, searchSession := readDocumentTestSession(t, f, searchOnly, chunks)
	searchHandle, err := searchScope.IssueHandle(searchCtx, ToolHandleSpec{
		Kind:             ToolHandleDocument,
		KBID:             kbID,
		DocumentID:       "doc-foreign",
		DocumentRevision: 1,
	}, 0)
	require.NoError(t, err)
	denied := searchSession.readDocument(searchCtx, readArguments{ID: searchHandle.Token})
	require.Equal(t, "resource_unavailable", denied.Status)
	require.Empty(t, denied.Items)
}

func TestReadDocumentRejectsMismatchedCursorAndInvalidArguments(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "游标资料库")
	contents := make([]string, 6)
	for index := range contents {
		contents[index] = fmt.Sprintf("游标正文%02d。", index)
	}
	chunks := readDocumentTestAddDocument(t, f, kbID, owner.TenantID, "doc-cursor", contents)
	otherChunks := readDocumentTestAddDocument(t, f, kbID, owner.TenantID, "doc-other", []string{"另一份材料。"})
	allChunks := append(chunks, otherChunks...)
	ctx, scope, _, session := readDocumentTestSession(t, f, owner, allChunks)
	docHandle, err := scope.IssueHandle(ctx, ToolHandleSpec{
		Kind:             ToolHandleDocument,
		KBID:             kbID,
		DocumentID:       "doc-cursor",
		DocumentRevision: 1,
	}, 0)
	require.NoError(t, err)
	otherHandle, err := scope.IssueHandle(ctx, ToolHandleSpec{
		Kind:             ToolHandleDocument,
		KBID:             kbID,
		DocumentID:       "doc-other",
		DocumentRevision: 1,
	}, 0)
	require.NoError(t, err)
	chunkHandle, err := scope.IssueHandle(ctx, ToolHandleSpec{
		Kind:             ToolHandleChunk,
		KBID:             kbID,
		DocumentID:       "doc-cursor",
		ChunkID:          chunks[0].ID,
		DocumentRevision: 1,
		ContentRevision:  1,
	}, 0)
	require.NoError(t, err)
	libraryHandle, err := scope.IssueHandle(ctx, ToolHandleSpec{Kind: ToolHandleLibrary, KBID: kbID}, 0)
	require.NoError(t, err)

	first := session.readDocument(ctx, readArguments{ID: docHandle.Token})
	require.Equal(t, "ok", first.Status)
	require.NotEmpty(t, first.NextCursor)

	mismatchContext := 2
	changedContext := session.readDocument(ctx, readArguments{
		ID:      docHandle.Token,
		Context: &mismatchContext,
		Cursor:  first.NextCursor,
		View:    readDocumentViewText,
	})
	require.Equal(t, "resource_unavailable", changedContext.Status)

	wrongTarget := session.readDocument(ctx, readArguments{
		ID:     otherHandle.Token,
		Cursor: first.NextCursor,
	})
	require.Equal(t, "resource_unavailable", wrongTarget.Status)
	wrongKind := session.readDocument(ctx, readArguments{
		ID:     chunkHandle.Token,
		Cursor: first.NextCursor,
	})
	require.Equal(t, "resource_unavailable", wrongKind.Status)
	tampered := session.readDocument(ctx, readArguments{
		ID:     docHandle.Token,
		Cursor: first.NextCursor + "x",
	})
	require.Equal(t, "resource_unavailable", tampered.Status)
	wrongHandleKind := session.readDocument(ctx, readArguments{ID: libraryHandle.Token})
	require.Equal(t, "resource_unavailable", wrongHandleKind.Status)

	invalidView := session.readDocument(ctx, readArguments{
		ID:   docHandle.Token,
		View: "outline",
	})
	require.Equal(t, "invalid_argument", invalidView.Status)
	tooMuchContext := 3
	invalidContext := session.readDocument(ctx, readArguments{
		ID:      docHandle.Token,
		Context: &tooMuchContext,
	})
	require.Equal(t, "invalid_argument", invalidContext.Status)
	negativeContext := -1
	negative := session.readDocument(ctx, readArguments{
		ID:      docHandle.Token,
		Context: &negativeContext,
	})
	require.Equal(t, "invalid_argument", negative.Status)
}
