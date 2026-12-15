package bankspace

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	readDocumentViewText          = "text"
	readDocumentDefaultContext    = 1
	readDocumentMaxContext        = 2
	readDocumentMaxChunks         = 5
	readDocumentMaxRunes          = 4000
	readDocumentListPageSize      = 1000
	readDocumentCursorKind        = "read_document"
	readDocumentCursorVersion     = 1
	readDocumentTargetDocument    = "document"
	readDocumentTargetChunk       = "chunk"
	readDocumentRolePage          = "page"
	readDocumentRoleFocus         = "focus"
	readDocumentRoleContextBefore = "context_before"
	readDocumentRoleContextAfter  = "context_after"
)

type readDocumentSlice struct {
	ChunkID string `json:"chunk_id"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
}

type readDocumentCursorState struct {
	Kind                 string              `json:"kind"`
	Version              int                 `json:"version"`
	Target               string              `json:"target"`
	View                 string              `json:"view"`
	Context              int                 `json:"context"`
	KBID                 string              `json:"kb_id"`
	DocumentID           string              `json:"document_id"`
	DocumentRevision     int                 `json:"document_revision"`
	FocusChunkID         string              `json:"focus_chunk_id,omitempty"`
	FocusContentRevision int                 `json:"focus_content_revision,omitempty"`
	NextOrdinal          int                 `json:"next_ordinal,omitempty"`
	NextChunkID          string              `json:"next_chunk_id,omitempty"`
	NextContentRevision  int                 `json:"next_content_revision,omitempty"`
	NextStart            int                 `json:"next_start,omitempty"`
	Pending              []readDocumentSlice `json:"pending,omitempty"`
	WindowRevisions      map[string]int      `json:"window_revisions,omitempty"`
	Deadline             string              `json:"deadline"`
}

type readDocumentDelivery struct {
	items  []any
	failed error
}

// readDocument serves read_document for both a document handle and a chunk
// handle. Page and cursor state are immutable, so retrying the same cursor
// returns the same logical slice.
func (t *ToolSession) readDocument(ctx context.Context, a readArguments) ToolResult {
	if t == nil || t.scope == nil || t.scope.service == nil || ctx == nil {
		return toolFailure("resource_unavailable")
	}
	view, contextCount, ok := readDocumentValidateArguments(a)
	if !ok {
		return toolFailure("invalid_argument")
	}
	if t.chunks == nil {
		return toolFailure("dependency_unavailable")
	}
	handle, err := t.scope.ResolveHandle(ctx, a.ID)
	if err != nil {
		return toolFailure(readDocumentErrorStatus(err))
	}
	if handle.Kind != ToolHandleDocument && handle.Kind != ToolHandleChunk {
		return toolFailure("resource_unavailable")
	}
	libraries, err := t.libraries(ctx)
	if err != nil {
		return toolFailure(readDocumentErrorStatus(err))
	}
	lib, allowed := libraries[handle.KBID]
	if !allowed || lib.KBID() != handle.KBID || lib.Library.ID != handle.KBID ||
		lib.Library.TenantID == 0 || !isDocumentLibrary(lib.Library.Type) ||
		!lib.Capability.AllowsAction(ToolActionReadDocument) ||
		lib.Capability.ReadScope != ToolReadScopeContext {
		return toolFailure("resource_unavailable")
	}
	doc, err := t.document(ctx, lib, handle.DocumentID)
	if err != nil {
		return toolFailure(readDocumentErrorStatus(err))
	}
	if doc == nil || doc.ID != handle.DocumentID || doc.KnowledgeBaseID != handle.KBID ||
		doc.TenantID != lib.Library.TenantID || handle.DocumentRevision != doc.DocumentRevision {
		return toolFailure("resource_unavailable")
	}

	var cursor readDocumentCursorState
	hasCursor := a.Cursor != ""
	if hasCursor {
		if err := t.decodeCursor(ctx, a.Cursor, &cursor); err != nil {
			return toolFailure(readDocumentErrorStatus(err))
		}
		if !readDocumentCursorMatches(&cursor, handle, doc, view, contextCount, t.scope.service.now().UTC()) {
			return toolFailure("resource_unavailable")
		}
	}
	chunks, err := t.readDocumentListChunks(ctx, lib, doc)
	if err != nil {
		return toolFailure(readDocumentErrorStatus(err))
	}
	if len(chunks) == 0 {
		return toolFailure("empty")
	}
	if handle.Kind == ToolHandleDocument {
		return t.readDocumentDocumentPage(ctx, lib, doc, handle, chunks, view, contextCount, hasCursor, &cursor)
	}
	return t.readDocumentChunkWindow(ctx, lib, doc, handle, chunks, view, contextCount, hasCursor, &cursor)
}

func readDocumentValidateArguments(a readArguments) (string, int, bool) {
	if !validToolIdentifier(a.ID, 256) {
		return "", 0, false
	}
	if a.Cursor != "" && !validToolIdentifier(a.Cursor, 256) {
		return "", 0, false
	}
	view := a.View
	if view == "" {
		view = readDocumentViewText
	}
	if view != readDocumentViewText {
		return "", 0, false
	}
	contextCount := readDocumentDefaultContext
	if a.Context != nil {
		contextCount = *a.Context
	}
	if contextCount < 0 || contextCount > readDocumentMaxContext {
		return "", 0, false
	}
	return view, contextCount, true
}

func (t *ToolSession) readDocumentDocumentPage(
	ctx context.Context,
	lib ToolLibrary,
	doc *types.Knowledge,
	handle ToolHandle,
	chunks []*types.Chunk,
	view string,
	contextCount int,
	hasCursor bool,
	cursor *readDocumentCursorState,
) ToolResult {
	startOrdinal := 0
	startOffset := 0
	if hasCursor {
		startOrdinal = cursor.NextOrdinal
		startOffset = cursor.NextStart
		if startOrdinal < 0 || startOrdinal >= len(chunks) ||
			chunks[startOrdinal].ID != cursor.NextChunkID ||
			chunks[startOrdinal].ContentRevision != cursor.NextContentRevision {
			return toolFailure("resource_unavailable")
		}
		chunkRunes := len([]rune(chunks[startOrdinal].Content))
		if startOffset < 0 || startOffset >= chunkRunes {
			return toolFailure("resource_unavailable")
		}
	}

	slices, nextOrdinal, nextOffset, truncated, ok := readDocumentPlanPage(chunks, startOrdinal, startOffset)
	if !ok {
		return toolFailure("resource_unavailable")
	}
	roles := make(map[string]string, len(slices))
	for _, slice := range slices {
		roles[slice.ChunkID] = readDocumentRolePage
	}
	delivery := t.readDocumentDeliver(ctx, lib, doc, chunks, slices, roles)
	if delivery.failed != nil {
		return readDocumentDeliveryFailure(delivery)
	}
	if len(delivery.items) == 0 {
		return toolFailure("empty")
	}

	result := toolSuccess(delivery.items)
	result.Truncated = truncated
	if nextOrdinal >= len(chunks) {
		return result
	}
	nextState := readDocumentCursorState{
		Kind:                readDocumentCursorKind,
		Version:             readDocumentCursorVersion,
		Target:              readDocumentTargetDocument,
		View:                view,
		Context:             contextCount,
		KBID:                handle.KBID,
		DocumentID:          doc.ID,
		DocumentRevision:    doc.DocumentRevision,
		NextOrdinal:         nextOrdinal,
		NextChunkID:         chunks[nextOrdinal].ID,
		NextContentRevision: chunks[nextOrdinal].ContentRevision,
		NextStart:           nextOffset,
	}
	readDocumentRefreshCursorDeadline(&nextState, ctx, t.scope.service)
	token, err := t.cursor(ctx, &nextState)
	if err != nil {
		return readDocumentCursorFailure(result)
	}
	result.HasMore = true
	result.NextCursor = token
	return result
}

// readDocumentPlanPage selects at most five whole-order chunks and at most
// 4,000 Unicode code points. A long chunk yields a continuation offset inside
// that same chunk.
func readDocumentPlanPage(
	chunks []*types.Chunk,
	ordinal int,
	offset int,
) ([]readDocumentSlice, int, int, bool, bool) {
	if ordinal < 0 || ordinal > len(chunks) || offset < 0 {
		return nil, 0, 0, false, false
	}
	slices := make([]readDocumentSlice, 0, readDocumentMaxChunks)
	remaining := readDocumentMaxRunes
	truncated := false
	currentOrdinal := ordinal
	currentOffset := offset
	for currentOrdinal < len(chunks) && len(slices) < readDocumentMaxChunks && remaining > 0 {
		content := []rune(chunks[currentOrdinal].Content)
		if currentOffset == len(content) {
			currentOrdinal++
			currentOffset = 0
			continue
		}
		if currentOffset < 0 || currentOffset > len(content) {
			return nil, 0, 0, false, false
		}
		available := len(content) - currentOffset
		take := min(available, remaining)
		if take <= 0 {
			break
		}
		end := currentOffset + take
		slices = append(slices, readDocumentSlice{
			ChunkID: chunks[currentOrdinal].ID,
			Start:   currentOffset,
			End:     end,
		})
		remaining -= take
		if end < len(content) {
			truncated = true
			currentOffset = end
			break
		}
		currentOrdinal++
		currentOffset = 0
	}
	return slices, currentOrdinal, currentOffset, truncated, true
}

func (t *ToolSession) readDocumentChunkWindow(
	ctx context.Context,
	lib ToolLibrary,
	doc *types.Knowledge,
	handle ToolHandle,
	chunks []*types.Chunk,
	view string,
	contextCount int,
	hasCursor bool,
	cursor *readDocumentCursorState,
) ToolResult {
	focusIndex := -1
	for index, chunk := range chunks {
		if chunk.ID == handle.ChunkID {
			focusIndex = index
			break
		}
	}
	if focusIndex < 0 {
		return toolFailure("resource_unavailable")
	}
	focus := chunks[focusIndex]
	if handle.ContentRevision != focus.ContentRevision {
		return toolFailure("resource_unavailable")
	}
	windowStart := max(0, focusIndex-contextCount)
	windowEnd := min(len(chunks)-1, focusIndex+contextCount)
	window := chunks[windowStart : windowEnd+1]
	focusOffset := focusIndex - windowStart
	roles := readDocumentWindowRoles(window, focusOffset)

	var (
		slices    []readDocumentSlice
		pending   []readDocumentSlice
		truncated bool
		nextState readDocumentCursorState
	)
	if hasCursor {
		if !readDocumentChunkCursorWindowMatches(cursor, chunks, windowStart, windowEnd, focusIndex) {
			return toolFailure("resource_unavailable")
		}
		windowByID := make(map[string]*types.Chunk, len(window))
		for _, chunk := range window {
			windowByID[chunk.ID] = chunk
		}
		var ok bool
		slices, pending, truncated, ok = readDocumentPlanPending(windowByID, cursor.Pending)
		if !ok {
			return toolFailure("resource_unavailable")
		}
		nextState = *cursor
		nextState.Pending = pending
		readDocumentRefreshCursorDeadline(&nextState, ctx, t.scope.service)
	} else {
		slices, pending, truncated = readDocumentAllocateChunkWindow(window, focusOffset, contextCount)
		revisions := make(map[string]int, len(window))
		for _, chunk := range window {
			revisions[chunk.ID] = chunk.ContentRevision
		}
		nextState = readDocumentCursorState{
			Kind:                 readDocumentCursorKind,
			Version:              readDocumentCursorVersion,
			Target:               readDocumentTargetChunk,
			View:                 view,
			Context:              contextCount,
			KBID:                 handle.KBID,
			DocumentID:           doc.ID,
			DocumentRevision:     doc.DocumentRevision,
			FocusChunkID:         focus.ID,
			FocusContentRevision: focus.ContentRevision,
			Pending:              pending,
			WindowRevisions:      revisions,
		}
		readDocumentRefreshCursorDeadline(&nextState, ctx, t.scope.service)
	}
	if len(slices) == 0 && len(pending) == 0 {
		return toolFailure("empty")
	}

	order := make(map[string]int, len(window))
	for index, chunk := range window {
		order[chunk.ID] = index
	}
	sort.SliceStable(slices, func(i, j int) bool {
		return order[slices[i].ChunkID] < order[slices[j].ChunkID]
	})

	delivery := t.readDocumentDeliver(ctx, lib, doc, chunks, slices, roles)
	if delivery.failed != nil {
		return readDocumentDeliveryFailure(delivery)
	}
	if len(delivery.items) == 0 {
		if len(pending) == 0 {
			return toolFailure("empty")
		}
		return toolFailure("resource_unavailable")
	}

	result := toolSuccess(delivery.items)
	result.Truncated = truncated
	if len(pending) == 0 {
		return result
	}
	nextState.Pending = pending
	token, err := t.cursor(ctx, &nextState)
	if err != nil {
		return readDocumentCursorFailure(result)
	}
	result.HasMore = true
	result.NextCursor = token
	return result
}

// readDocumentAllocateChunkWindow keeps the focus chunk first, then shares the
// remaining budget fairly between immediate neighbours before reaching farther
// neighbours. Output order is restored before delivery.
func readDocumentAllocateChunkWindow(
	window []*types.Chunk,
	focusOffset int,
	contextCount int,
) ([]readDocumentSlice, []readDocumentSlice, bool) {
	lengths := make([]int, len(window))
	for index, chunk := range window {
		lengths[index] = len([]rune(chunk.Content))
	}
	allocated := make([]int, len(window))
	remaining := readDocumentMaxRunes
	if focusOffset >= 0 && focusOffset < len(window) {
		take := min(lengths[focusOffset], remaining)
		allocated[focusOffset] = take
		remaining -= take
	}
	for distance := 1; distance <= contextCount && remaining > 0; distance++ {
		group := make([]int, 0, 2)
		if before := focusOffset - distance; before >= 0 && before < len(window) {
			group = append(group, before)
		}
		if after := focusOffset + distance; after >= 0 && after < len(window) {
			group = append(group, after)
		}
		remaining = readDocumentAllocateFair(lengths, allocated, group, remaining)
	}

	slices := make([]readDocumentSlice, 0, len(window))
	truncated := false
	for index, chunk := range window {
		if allocated[index] > 0 {
			slices = append(slices, readDocumentSlice{
				ChunkID: chunk.ID,
				Start:   0,
				End:     allocated[index],
			})
		}
		if allocated[index] < lengths[index] {
			truncated = true
		}
	}

	pending := make([]readDocumentSlice, 0, len(window))
	appendRemainder := func(index int) {
		if index < 0 || index >= len(window) || allocated[index] >= lengths[index] {
			return
		}
		pending = append(pending, readDocumentSlice{
			ChunkID: window[index].ID,
			Start:   allocated[index],
			End:     lengths[index],
		})
	}
	appendRemainder(focusOffset)
	for distance := 1; distance <= contextCount; distance++ {
		appendRemainder(focusOffset - distance)
		appendRemainder(focusOffset + distance)
	}
	return slices, pending, truncated
}

func readDocumentAllocateFair(lengths, allocated, group []int, budget int) int {
	active := make([]int, 0, len(group))
	for _, index := range group {
		if index >= 0 && index < len(lengths) && allocated[index] < lengths[index] {
			active = append(active, index)
		}
	}
	remaining := budget
	for remaining > 0 && len(active) > 0 {
		share := remaining / len(active)
		if share == 0 {
			share = 1
		}
		next := make([]int, 0, len(active))
		progress := false
		for _, index := range active {
			if remaining == 0 {
				next = append(next, index)
				continue
			}
			need := lengths[index] - allocated[index]
			take := min(need, share, remaining)
			if take > 0 {
				allocated[index] += take
				remaining -= take
				progress = true
			}
			if allocated[index] < lengths[index] {
				next = append(next, index)
			}
		}
		if !progress {
			break
		}
		active = next
	}
	return remaining
}

func readDocumentPlanPending(
	windowByID map[string]*types.Chunk,
	pending []readDocumentSlice,
) ([]readDocumentSlice, []readDocumentSlice, bool, bool) {
	slices := make([]readDocumentSlice, 0, len(pending))
	next := make([]readDocumentSlice, 0, len(pending))
	remaining := readDocumentMaxRunes
	usedChunks := 0
	for index, item := range pending {
		if remaining <= 0 || usedChunks >= readDocumentMaxChunks {
			next = append(next, pending[index:]...)
			break
		}
		chunk := windowByID[item.ChunkID]
		if chunk == nil {
			return nil, nil, false, false
		}
		chunkRunes := len([]rune(chunk.Content))
		if item.Start < 0 || item.End <= item.Start || item.End > chunkRunes {
			return nil, nil, false, false
		}
		take := min(item.End-item.Start, remaining)
		end := item.Start + take
		slices = append(slices, readDocumentSlice{
			ChunkID: item.ChunkID,
			Start:   item.Start,
			End:     end,
		})
		usedChunks++
		remaining -= take
		if end < item.End {
			next = append(next, readDocumentSlice{
				ChunkID: item.ChunkID,
				Start:   end,
				End:     item.End,
			})
			next = append(next, pending[index+1:]...)
			return slices, next, true, true
		}
	}
	return slices, next, false, true
}

func readDocumentWindowRoles(window []*types.Chunk, focusOffset int) map[string]string {
	roles := make(map[string]string, len(window))
	for index, chunk := range window {
		switch {
		case index < focusOffset:
			roles[chunk.ID] = readDocumentRoleContextBefore
		case index == focusOffset:
			roles[chunk.ID] = readDocumentRoleFocus
		default:
			roles[chunk.ID] = readDocumentRoleContextAfter
		}
	}
	return roles
}

func (t *ToolSession) readDocumentDeliver(
	ctx context.Context,
	lib ToolLibrary,
	doc *types.Knowledge,
	chunks []*types.Chunk,
	slices []readDocumentSlice,
	roles map[string]string,
) readDocumentDelivery {
	byID := make(map[string]*types.Chunk, len(chunks))
	for _, chunk := range chunks {
		if chunk != nil {
			byID[chunk.ID] = chunk
		}
	}
	passageCtx := context.WithValue(ctx, toolActionKey{}, ToolActionReadDocument)
	out := readDocumentDelivery{items: make([]any, 0, len(slices))}
	for _, slice := range slices {
		chunk := byID[slice.ChunkID]
		if chunk == nil {
			out.failed = toolResourceUnavailable()
			return out
		}
		item, err := t.passage(passageCtx, lib, doc, chunk, slice.Start, slice.End)
		if err != nil {
			out.failed = err
			return out
		}
		if item == nil {
			out.failed = toolResourceUnavailable()
			return out
		}
		if role := roles[chunk.ID]; role != "" {
			item["role"] = role
		}
		out.items = append(out.items, item)
	}
	return out
}

func readDocumentDeliveryFailure(delivery readDocumentDelivery) ToolResult {
	if delivery.failed == nil {
		return toolFailure("dependency_unavailable")
	}
	if errors.Is(delivery.failed, errToolBudget) {
		if len(delivery.items) == 0 {
			return toolFailure("budget_exhausted")
		}
		result := toolSuccess(delivery.items)
		result.Status = "budget_exhausted"
		result.Partial = true
		result.Truncated = true
		result.Message = "证据预算已用尽，仅返回已核准的片段。"
		return result
	}
	if toolSearchProtectedError(delivery.failed) {
		return toolFailure("resource_unavailable")
	}
	if len(delivery.items) == 0 {
		return toolFailure(readDocumentErrorStatus(delivery.failed))
	}
	result := toolSuccess(delivery.items)
	result.Status = "partial"
	result.Partial = true
	result.Truncated = true
	result.Message = "部分内容暂时无法读取，请按已核准片段收尾。"
	return result
}

func readDocumentCursorFailure(result ToolResult) ToolResult {
	result.Status = "partial"
	result.Partial = true
	result.Truncated = true
	result.HasMore = false
	result.NextCursor = ""
	result.Message = "内容尚未读完，续读游标暂时不可用。"
	return result
}

func readDocumentErrorStatus(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errToolBudget) {
		return "budget_exhausted"
	}
	if toolSearchProtectedError(err) {
		return "resource_unavailable"
	}
	if errors.Is(err, ErrInvalid) {
		return "invalid_argument"
	}
	return "dependency_unavailable"
}

func (t *ToolSession) readDocumentListChunks(
	ctx context.Context,
	lib ToolLibrary,
	doc *types.Knowledge,
) ([]*types.Chunk, error) {
	if t == nil || t.chunks == nil || lib.KBID() != doc.KnowledgeBaseID ||
		lib.Library.TenantID != doc.TenantID || doc.TenantID == 0 {
		return nil, toolResourceUnavailable()
	}
	tenantCtx := types.WithExecutionTenant(ctx, doc.TenantID)
	byID := make(map[string]*types.Chunk)
	pageNumber := 1
	for {
		page := &types.Pagination{Page: pageNumber, PageSize: readDocumentListPageSize}
		result, err := t.chunks.ListPagedChunksByKnowledgeID(
			tenantCtx,
			doc.ID,
			page,
			[]types.ChunkType{types.ChunkTypeText},
		)
		if err != nil {
			if toolSearchProtectedError(err) {
				return nil, toolResourceUnavailable()
			}
			return nil, err
		}
		if result == nil || result.Total < 0 {
			return nil, scopeUnavailable()
		}
		rows, ok := readDocumentPageRows(result.Data)
		if !ok {
			return nil, scopeUnavailable()
		}
		if len(rows) == 0 {
			break
		}
		for _, chunk := range rows {
			if chunk == nil {
				continue
			}
			if chunk.ID == "" || chunk.TenantID != doc.TenantID ||
				chunk.KnowledgeID != doc.ID || chunk.KnowledgeBaseID != doc.KnowledgeBaseID {
				return nil, toolResourceUnavailable()
			}
			if (chunk.ChunkType != types.ChunkTypeText && chunk.ChunkType != "") || !chunk.IsEnabled ||
				chunk.IndexStatus != "" && chunk.IndexStatus != "ready" ||
				!utf8.ValidString(chunk.Content) || strings.TrimSpace(chunk.Content) == "" {
				continue
			}
			if _, exists := byID[chunk.ID]; !exists {
				byID[chunk.ID] = chunk
			}
		}
		if int64(pageNumber*page.GetPageSize()) >= result.Total {
			break
		}
		pageNumber++
	}
	chunks := make([]*types.Chunk, 0, len(byID))
	for _, chunk := range byID {
		chunks = append(chunks, chunk)
	}
	sort.SliceStable(chunks, func(i, j int) bool {
		if chunks[i].ChunkIndex != chunks[j].ChunkIndex {
			return chunks[i].ChunkIndex < chunks[j].ChunkIndex
		}
		if chunks[i].StartAt != chunks[j].StartAt {
			return chunks[i].StartAt < chunks[j].StartAt
		}
		return chunks[i].ID < chunks[j].ID
	})
	return chunks, nil
}

func readDocumentPageRows(data any) ([]*types.Chunk, bool) {
	switch rows := data.(type) {
	case nil:
		return nil, true
	case []*types.Chunk:
		return rows, true
	case []types.Chunk:
		out := make([]*types.Chunk, len(rows))
		for index := range rows {
			out[index] = &rows[index]
		}
		return out, true
	default:
		return nil, false
	}
}

func readDocumentCursorMatches(
	state *readDocumentCursorState,
	handle ToolHandle,
	doc *types.Knowledge,
	view string,
	contextCount int,
	now time.Time,
) bool {
	if state == nil || state.Kind != readDocumentCursorKind || state.Version != readDocumentCursorVersion ||
		state.View != view || state.Context != contextCount ||
		state.KBID != handle.KBID || state.DocumentID != handle.DocumentID ||
		state.DocumentRevision != doc.DocumentRevision {
		return false
	}
	if state.Deadline == "" {
		return false
	}
	deadline, err := time.Parse(time.RFC3339Nano, state.Deadline)
	if err != nil || !deadline.After(now) {
		return false
	}
	switch handle.Kind {
	case ToolHandleDocument:
		return state.Target == readDocumentTargetDocument &&
			state.FocusChunkID == "" && state.FocusContentRevision == 0 &&
			state.NextOrdinal >= 0 && state.NextStart >= 0 &&
			validToolIdentifier(state.NextChunkID, 256) && state.NextContentRevision >= 0 &&
			len(state.Pending) == 0 && len(state.WindowRevisions) == 0
	case ToolHandleChunk:
		if state.Target != readDocumentTargetChunk || state.FocusChunkID != handle.ChunkID ||
			!validToolIdentifier(state.FocusChunkID, 256) || state.FocusContentRevision < 0 ||
			state.NextOrdinal != 0 || state.NextStart != 0 || state.NextChunkID != "" ||
			state.NextContentRevision != 0 || len(state.Pending) == 0 ||
			len(state.Pending) > readDocumentMaxChunks || len(state.WindowRevisions) == 0 ||
			len(state.WindowRevisions) > readDocumentMaxChunks {
			return false
		}
		focusRevision, ok := state.WindowRevisions[state.FocusChunkID]
		if !ok || focusRevision != state.FocusContentRevision {
			return false
		}
		seen := make(map[string]struct{}, len(state.Pending))
		for _, slice := range state.Pending {
			if !validToolIdentifier(slice.ChunkID, 256) || slice.Start < 0 || slice.End <= slice.Start {
				return false
			}
			if _, duplicate := seen[slice.ChunkID]; duplicate {
				return false
			}
			if _, ok := state.WindowRevisions[slice.ChunkID]; !ok {
				return false
			}
			seen[slice.ChunkID] = struct{}{}
		}
		for chunkID, revision := range state.WindowRevisions {
			if !validToolIdentifier(chunkID, 256) || revision < 0 {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func readDocumentCursorDeadline(ctx context.Context, service *Service) time.Time {
	deadline := service.now().UTC().Add(DefaultToolHandleTTL)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.UTC().Before(deadline) {
		deadline = contextDeadline.UTC()
	}
	return deadline
}

func readDocumentRefreshCursorDeadline(state *readDocumentCursorState, ctx context.Context, service *Service) {
	deadline := readDocumentCursorDeadline(ctx, service)
	if existing, err := time.Parse(time.RFC3339Nano, state.Deadline); err == nil && existing.Before(deadline) {
		deadline = existing
	}
	state.Deadline = deadline.UTC().Format(time.RFC3339Nano)
}

func readDocumentChunkCursorWindowMatches(
	state *readDocumentCursorState,
	chunks []*types.Chunk,
	windowStart int,
	windowEnd int,
	focusIndex int,
) bool {
	if state == nil || focusIndex < 0 || focusIndex >= len(chunks) ||
		windowStart < 0 || windowEnd < focusIndex || windowEnd >= len(chunks) {
		return false
	}
	if len(state.WindowRevisions) != windowEnd-windowStart+1 {
		return false
	}
	for index := windowStart; index <= windowEnd; index++ {
		chunk := chunks[index]
		revision, ok := state.WindowRevisions[chunk.ID]
		if !ok || revision != chunk.ContentRevision {
			return false
		}
	}
	chunk := chunks[focusIndex]
	return state.FocusChunkID == chunk.ID &&
		state.FocusContentRevision == chunk.ContentRevision
}
