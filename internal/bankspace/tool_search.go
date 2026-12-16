package bankspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

const (
	toolSearchDefaultLimit         = 6
	toolSearchMaxLimit             = 10
	toolSearchMaxLibraries         = 10
	toolSearchMaxDocuments         = 20
	toolSearchMaxQueryRunes        = 200
	toolSearchMaxLiteralRunes      = 120
	toolSearchSnippetRunes         = 600
	toolSearchMaxRunes             = 3600
	toolSearchCandidatesPerLibrary = 20
	toolSearchSnapshotCapacity     = 200
	toolSearchLiteralBatchRows     = 500
	toolSearchLiteralSnapshotLimit = 120
	toolSearchCursorKind           = "search_knowledge"
	toolSearchCursorVersion        = 1

	toolSearchRerankApplied    = "applied"
	toolSearchRerankDisabled   = "disabled"
	toolSearchRerankFallback   = "fallback"
	toolSearchRerankEmpty      = "empty"
	toolSearchRerankNotApplied = "not_applied"

	toolSearchReasonGroupCandidate   = "group_candidate"
	toolSearchReasonQueued           = "queued"
	toolSearchReasonSelected         = "selected"
	toolSearchReasonDuplicate        = "duplicate"
	toolSearchReasonPoolLimit        = "pool_limit"
	toolSearchReasonForeign          = "foreign_candidate"
	toolSearchReasonInvalid          = "invalid_candidate"
	toolSearchReasonScopeRejected    = "scope_rejected"
	toolSearchReasonNonBody          = "non_body_chunk"
	toolSearchReasonStaleChunk       = "stale_chunk"
	toolSearchReasonVersionChanged   = "version_changed"
	toolSearchReasonLiteralMiss      = "literal_miss"
	toolSearchReasonEmptyChunk       = "empty_chunk"
	toolSearchReasonExcerptConflict  = "excerpt_conflict"
	toolSearchReasonChunkUnavailable = "chunk_unavailable"
	toolSearchReasonDependency       = "dependency_unavailable"
	toolSearchReasonCursor           = "cursor_unavailable"
	toolSearchReasonLibraryMissing   = "library_unavailable"
)

var errToolSearchModeUnavailable = errors.New("search mode unavailable")

type toolSearchModeState struct {
	KBID           string `json:"k"`
	ModeUsed       string `json:"m"`
	Rerank         string `json:"r"`
	FallbackReason string `json:"f,omitempty"`
	Degraded       bool   `json:"d,omitempty"`
}

type toolSearchCursorDoc struct {
	KBID       string `json:"k"`
	DocumentID string `json:"d"`
	Revision   int    `json:"r"`
}

type toolSearchCursorCandidate struct {
	Doc           int      `json:"d"`
	ChunkID       string   `json:"c"`
	ChunkRevision int      `json:"r"`
	GroupRank     int      `json:"g"`
	Rank          int      `json:"n"`
	Score         *float64 `json:"s,omitempty"`
	RerankScore   *float64 `json:"x,omitempty"`
}

type toolSearchScanPosition struct {
	DocumentID string `json:"d"`
	ChunkIndex int    `json:"i"`
	ChunkID    string `json:"c"`
}

type toolSearchLiteralScan struct {
	Targets       []string                `json:"k"`
	After         *toolSearchScanPosition `json:"a,omitempty"`
	Done          bool                    `json:"d,omitempty"`
	NextGroupRank int                     `json:"g"`
	NextRank      int                     `json:"n"`
}

type toolSearchCursorState struct {
	Kind          string                      `json:"kind"`
	Version       int                         `json:"version"`
	Query         string                      `json:"q"`
	QueryDigest   string                      `json:"qd"`
	Mode          string                      `json:"mode,omitempty"`
	Limit         int                         `json:"limit"`
	Targets       []string                    `json:"targets"`
	Filtered      bool                        `json:"filtered,omitempty"`
	DocumentIDs   []string                    `json:"document_ids,omitempty"`
	AuthDigest    string                      `json:"ad"`
	ScopeDigest   string                      `json:"sd"`
	Deadline      string                      `json:"deadline"`
	Offset        int                         `json:"offset,omitempty"`
	PoolTruncated bool                        `json:"pt,omitempty"`
	Partial       bool                        `json:"partial,omitempty"`
	Dependency    bool                        `json:"dependency,omitempty"`
	Modes         []toolSearchModeState       `json:"modes"`
	Docs          []toolSearchCursorDoc       `json:"docs,omitempty"`
	Candidates    []toolSearchCursorCandidate `json:"candidates,omitempty"`
	LiteralScan   *toolSearchLiteralScan      `json:"literal_scan,omitempty"`
}

type toolSearchSelection struct {
	targets      []string
	documents    []string
	filtered     bool
	handleModes  map[string]string
	emptyRequest bool
}

type toolSearchDocumentRef struct {
	kbID       string
	documentID string
}

type toolSearchWhitelist struct {
	byKB map[string]map[string]int
}

func (w toolSearchWhitelist) revision(kbID, documentID string) (int, bool) {
	documents := w.byKB[kbID]
	if documents == nil {
		return 0, false
	}
	revision, ok := documents[documentID]
	return revision, ok
}

func (w toolSearchWhitelist) documentIDs(kbID string) []string {
	documents := w.byKB[kbID]
	if len(documents) == 0 {
		return nil
	}
	out := make([]string, 0, len(documents))
	for documentID := range documents {
		out = append(out, documentID)
	}
	sort.Strings(out)
	return out
}

func (w toolSearchWhitelist) empty() bool {
	for _, documents := range w.byKB {
		if len(documents) > 0 {
			return false
		}
	}
	return true
}

type toolSearchSeed struct {
	kbID             string
	documentID       string
	documentRevision int
	chunkID          string
	chunkRevision    int
	groupRank        int
	rank             int
	score            *float64
	rerankScore      *float64
}

type toolSearchGroupKey struct {
	tenantID         uint64
	embedding        string
	mode             string
	wantsRerank      bool
	readScope        string
	excerptOnly      bool
	watermark        bool
	printRestricted  bool
	originalDelivery bool
	fallbackKeyword  bool
	fallbackSemantic bool
}

type toolSearchGroup struct {
	key             toolSearchGroupKey
	kbIDs           []string
	documents       []string
	primaryKBID     string
	matchCount      int
	topK            int
	fallbackAllowed bool
}

type toolSearchRerankSetup struct {
	wanted         bool
	policyOff      bool
	valid          bool
	modelID        string
	threshold      float64
	fallbackReason string
}

type toolSearchGroupOutcome struct {
	results        []*types.SearchResult
	modeUsed       string
	rerank         string
	fallbackReason string
	degraded       bool
	capped         bool
	err            error
}

type toolSearchSnapshotBuilder struct {
	docIndex   map[string]int
	docs       []toolSearchCursorDoc
	candidates []toolSearchCursorCandidate
}

func newToolSearchSnapshotBuilder(docs []toolSearchCursorDoc, candidates []toolSearchCursorCandidate) *toolSearchSnapshotBuilder {
	builder := &toolSearchSnapshotBuilder{
		docIndex:   make(map[string]int, len(docs)),
		docs:       append([]toolSearchCursorDoc(nil), docs...),
		candidates: append([]toolSearchCursorCandidate(nil), candidates...),
	}
	for index, doc := range builder.docs {
		builder.docIndex[doc.KBID+"\x00"+doc.DocumentID] = index
	}
	return builder
}

func (b *toolSearchSnapshotBuilder) add(seed toolSearchSeed) {
	key := seed.kbID + "\x00" + seed.documentID
	docIndex, ok := b.docIndex[key]
	if !ok {
		docIndex = len(b.docs)
		b.docIndex[key] = docIndex
		b.docs = append(b.docs, toolSearchCursorDoc{
			KBID:       seed.kbID,
			DocumentID: seed.documentID,
			Revision:   seed.documentRevision,
		})
	}
	b.candidates = append(b.candidates, toolSearchCursorCandidate{
		Doc:           docIndex,
		ChunkID:       seed.chunkID,
		ChunkRevision: seed.chunkRevision,
		GroupRank:     seed.groupRank,
		Rank:          seed.rank,
		Score:         toolSearchCloneScore(seed.score),
		RerankScore:   toolSearchCloneScore(seed.rerankScore),
	})
}

func toolSearchCloneScore(value *float64) *float64 {
	if value == nil || !toolSearchFinite(*value) {
		return nil
	}
	copyValue := *value
	return &copyValue
}

func toolSearchFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func toolSearchDiagnostic(
	kbID, documentID, chunkID, reason string,
	rank int,
	score, rerankScore *float64,
) ToolDiagnostic {
	return ToolDiagnostic{
		KBID:        kbID,
		DocumentID:  documentID,
		ChunkID:     chunkID,
		Reason:      reason,
		Rank:        rank,
		Score:       toolSearchCloneScore(score),
		RerankScore: toolSearchCloneScore(rerankScore),
	}
}

func (t *ToolSession) searchKnowledge(ctx context.Context, a searchArguments) ToolResult {
	if t == nil || t.scope == nil || t.scope.service == nil || ctx == nil {
		return toolFailure("resource_unavailable")
	}
	query, limit, status := toolSearchValidateArguments(a)
	if status != "" {
		return toolFailure(status)
	}
	if a.KBIDs != nil && len(a.KBIDs) == 0 || a.DocumentIDs != nil && len(a.DocumentIDs) == 0 {
		return toolFailure("empty")
	}
	service := t.scope.service
	if service.db == nil || service.search == nil || service.search.documents == nil {
		return toolFailure("dependency_unavailable")
	}
	live, err := t.libraries(ctx)
	if err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	if t.chunks == nil {
		return toolFailure("dependency_unavailable")
	}
	if a.Cursor != "" {
		return t.toolSearchContinue(ctx, live, a, query, limit)
	}
	return t.toolSearchStart(ctx, live, a, query, limit)
}

func toolSearchValidateArguments(a searchArguments) (string, int, string) {
	query := strings.TrimSpace(a.Query)
	if query == "" || !utf8.ValidString(query) || strings.IndexFunc(query, unicode.IsControl) >= 0 ||
		utf8.RuneCountInString(query) > toolSearchMaxQueryRunes {
		return "", 0, "invalid_argument"
	}
	if a.Mode != "" && !slices.Contains(toolModeOrder, a.Mode) {
		return "", 0, "invalid_argument"
	}
	if a.Mode == ToolModeLiteral && utf8.RuneCountInString(query) > toolSearchMaxLiteralRunes {
		return "", 0, "invalid_argument"
	}
	if len(a.KBIDs) > toolSearchMaxLibraries || len(a.DocumentIDs) > toolSearchMaxDocuments {
		return "", 0, "scope_too_large"
	}
	for _, handle := range a.KBIDs {
		if !validToolIdentifier(handle, 256) {
			return "", 0, "invalid_argument"
		}
	}
	for _, handle := range a.DocumentIDs {
		if !validToolIdentifier(handle, 256) {
			return "", 0, "invalid_argument"
		}
	}
	if a.Cursor != "" && !validToolIdentifier(a.Cursor, 256) {
		return "", 0, "invalid_argument"
	}
	limit := a.Limit
	if limit == 0 {
		limit = toolSearchDefaultLimit
	}
	if limit < 1 || limit > toolSearchMaxLimit {
		return "", 0, "invalid_argument"
	}
	return query, limit, ""
}

func (t *ToolSession) toolSearchStart(
	ctx context.Context,
	live map[string]ToolLibrary,
	a searchArguments,
	query string,
	limit int,
) ToolResult {
	selection, err := t.toolSearchInitialSelection(ctx, live, a)
	if err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	if selection.emptyRequest || len(selection.targets) == 0 {
		return toolFailure("empty")
	}
	modeStates, modeByKB, err := toolSearchSelectModes(live, selection, a.Mode)
	if err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	literalRequested := a.Mode == ToolModeLiteral
	for _, state := range modeStates {
		literalRequested = literalRequested || state.ModeUsed == ToolModeLiteral
	}
	if literalRequested && utf8.RuneCountInString(query) > toolSearchMaxLiteralRunes {
		return toolFailure("invalid_argument")
	}
	authDigest, err := toolSearchAuthDigest(selection.targets, live)
	if err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	whitelist, scopeDigest, err := t.toolSearchLoadWhitelist(
		ctx, live, selection.targets, selection.documents, selection.filtered,
	)
	if err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	handles, err := t.toolSearchIssueLibraryHandles(ctx, selection.targets)
	if err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	if whitelist.empty() {
		return toolSearchResultWithModes(toolFailure("empty"), modeStates, handles)
	}

	service := t.scope.service
	needsPublicLibraries := false
	for _, state := range modeStates {
		if state.ModeUsed != ToolModeLiteral {
			needsPublicLibraries = true
			break
		}
	}
	objects := map[string]*types.KnowledgeBase{}
	embeddingKeys := map[string]string{}
	if needsPublicLibraries {
		if service.search.libraries == nil {
			return toolFailure("dependency_unavailable")
		}
		objects, err = service.loadToolKnowledgeBases(
			ctx, service.db.WithContext(ctx), toolSearchExpectedTenants(selection.targets, live),
		)
		if err != nil {
			return toolFailure("dependency_unavailable")
		}
		publicKBs := make([]*types.KnowledgeBase, 0, len(selection.targets))
		for _, kbID := range selection.targets {
			if object := objects[kbID]; object != nil {
				publicKBs = append(publicKBs, object)
			}
		}
		if len(publicKBs) > 0 {
			embeddingKeys = service.search.libraries.ResolveEmbeddingModelKeys(ctx, publicKBs)
		}
	}
	verifiedLive, err := t.toolSearchVerifiedLibraries(ctx, selection.targets, authDigest)
	if err != nil {
		return toolSearchResultWithModes(toolFailure(toolSearchErrorStatus(err)), modeStates, handles)
	}
	live = verifiedLive

	wantsRerank := make(map[string]bool, len(selection.targets))
	anyWantsRerank := false
	for _, kbID := range selection.targets {
		wanted := toolSearchLibraryWantsRerank(live[kbID], modeStates[modeByKB[kbID]].ModeUsed)
		wantsRerank[kbID] = wanted
		anyWantsRerank = anyWantsRerank || wanted
	}
	settings, err := service.retrievalSettings(ctx)
	if err != nil {
		return toolFailure("dependency_unavailable")
	}
	rerankSetup := toolSearchRerankSetup{}
	if anyWantsRerank {
		rerankSetup = t.toolSearchPrepareRerank(ctx, settings)
	}

	groups, diagnostics, missingLibrary := toolSearchBuildGroups(
		selection.targets, live, objects, embeddingKeys, modeStates, modeByKB, wantsRerank, whitelist,
	)
	partial := missingLibrary
	dependency := missingLibrary
	poolTruncated := false
	perKB := make(map[string][]toolSearchSeed, len(selection.targets))
	seenChunks := make(map[string]struct{})
	groupSuccesses := 0
	var groupFailureStatus string
	for _, group := range groups {
		ctxErr := ctx.Err()
		if ctxErr != nil {
			dependency = true
			partial = true
			groupFailureStatus = "dependency_unavailable"
			break
		}
		group.topK = settings.TopK
		group.matchCount = settings.TopK
		if group.key.wantsRerank && rerankSetup.valid {
			group.matchCount = settings.Recall
		}
		outcome := t.toolSearchExecuteGroup(ctx, group, query, rerankSetup)
		if outcome.err != nil {
			status := toolSearchErrorStatus(outcome.err)
			if groupFailureStatus == "" || status == "resource_unavailable" {
				groupFailureStatus = status
			}
			partial = true
			dependency = true
			rerank, reason, _ := toolSearchRerankSetupStatus(rerankSetup, group.key.wantsRerank)
			reason = toolSearchCombineReasons(status, reason)
			for _, kbID := range group.kbIDs {
				mode := &modeStates[modeByKB[kbID]]
				mode.Rerank = rerank
				mode.FallbackReason = reason
				mode.Degraded = true
				diagnostics = append(diagnostics, toolSearchDiagnostic(
					kbID, "", "", toolSearchReasonDependency, 0, nil, nil,
				))
			}
			continue
		}
		groupSuccesses++
		for _, kbID := range group.kbIDs {
			mode := &modeStates[modeByKB[kbID]]
			mode.ModeUsed = outcome.modeUsed
			mode.Rerank = outcome.rerank
			mode.FallbackReason = outcome.fallbackReason
			mode.Degraded = outcome.degraded
		}
		if outcome.capped {
			poolTruncated = true
		}
		groupCapped, groupPartial := toolSearchExtractGroupResults(
			group, outcome.results, whitelist, perKB, seenChunks, &diagnostics,
		)
		poolTruncated = poolTruncated || groupCapped
		partial = partial || groupPartial
	}
	for _, kbID := range selection.targets {
		seeds := perKB[kbID]
		if len(seeds) <= toolSearchCandidatesPerLibrary {
			continue
		}
		poolTruncated = true
		for _, dropped := range seeds[toolSearchCandidatesPerLibrary:] {
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				dropped.kbID, dropped.documentID, dropped.chunkID,
				toolSearchReasonPoolLimit, dropped.groupRank, dropped.score, dropped.rerankScore,
			))
		}
		perKB[kbID] = seeds[:toolSearchCandidatesPerLibrary]
	}

	literalTargets := make([]string, 0, len(selection.targets))
	for _, kbID := range selection.targets {
		if modeStates[modeByKB[kbID]].ModeUsed == ToolModeLiteral && len(whitelist.documentIDs(kbID)) > 0 {
			literalTargets = append(literalTargets, kbID)
		}
	}
	var literalScanState *toolSearchLiteralScan
	if len(literalTargets) > 0 {
		literalScanState = &toolSearchLiteralScan{Targets: literalTargets}
		nonLiteralCount := 0
		for _, seeds := range perKB {
			nonLiteralCount += len(seeds)
		}
		scanLimit := min(toolSearchLiteralSnapshotLimit, toolSearchSnapshotCapacity-nonLiteralCount)
		if scanLimit > 0 {
			scanned, scanErr := t.toolSearchScanLiteral(
				ctx, whitelist, literalTargets, selection.documents, selection.filtered,
				query, *literalScanState, scanLimit,
			)
			if scanErr != nil {
				partial = true
				dependency = true
				literalScanState.Done = true
				diagnostics = append(diagnostics, toolSearchDiagnostic(
					"", "", "", toolSearchReasonDependency, 0, nil, nil,
				))
			} else {
				for _, seed := range scanned.seeds {
					perKB[seed.kbID] = append(perKB[seed.kbID], seed)
				}
				literalScanState.After = scanned.after
				literalScanState.Done = scanned.done
				literalScanState.NextGroupRank = scanned.nextGroupRank
				poolTruncated = poolTruncated || scanned.truncated
			}
		}
	}

	if len(groups) > 0 && groupSuccesses == 0 && len(literalTargets) == 0 {
		status := groupFailureStatus
		if status == "" || status == "invalid_argument" || status == "mode_unavailable" || status == "scope_too_large" {
			status = "dependency_unavailable"
		}
		result := toolFailure(status)
		result.Partial = partial
		result.Diagnostics = diagnostics
		return toolSearchResultWithModes(result, modeStates, handles)
	}

	seeds := toolSearchRoundRobinSeeds(selection.targets, perKB)
	builder := newToolSearchSnapshotBuilder(nil, nil)
	for index := range seeds {
		seeds[index].rank = index + 1
		builder.add(seeds[index])
	}
	deadline := toolSearchCursorDeadline(ctx, t.scope.service)
	state := toolSearchCursorState{
		Kind:          toolSearchCursorKind,
		Version:       toolSearchCursorVersion,
		Query:         query,
		QueryDigest:   toolSearchDigestString(query),
		Mode:          a.Mode,
		Limit:         limit,
		Targets:       append([]string(nil), selection.targets...),
		Filtered:      selection.filtered,
		DocumentIDs:   append([]string(nil), selection.documents...),
		AuthDigest:    authDigest,
		ScopeDigest:   scopeDigest,
		Deadline:      deadline.Format(time.RFC3339Nano),
		PoolTruncated: poolTruncated,
		Partial:       partial,
		Dependency:    dependency,
		Modes:         modeStates,
		Docs:          builder.docs,
		Candidates:    builder.candidates,
		LiteralScan:   literalScanState,
	}
	if state.LiteralScan != nil {
		state.LiteralScan.NextRank = len(state.Candidates) + 1
	}
	for _, candidate := range state.Candidates {
		if candidate.Doc < 0 || candidate.Doc >= len(state.Docs) {
			continue
		}
		doc := state.Docs[candidate.Doc]
		diagnostics = append(diagnostics, toolSearchDiagnostic(
			doc.KBID, doc.DocumentID, candidate.ChunkID,
			toolSearchReasonGroupCandidate, candidate.GroupRank,
			candidate.Score, candidate.RerankScore,
		))
	}
	renderLive, err := t.toolSearchVerifiedLibraries(ctx, selection.targets, authDigest)
	if err != nil {
		result := toolFailure(toolSearchErrorStatus(err))
		result.Diagnostics = diagnostics
		return toolSearchResultWithModes(result, modeStates, handles)
	}
	return t.toolSearchRenderPage(ctx, renderLive, whitelist, handles, &state, diagnostics)
}

func (t *ToolSession) toolSearchContinue(
	ctx context.Context,
	live map[string]ToolLibrary,
	a searchArguments,
	query string,
	limit int,
) ToolResult {
	var state toolSearchCursorState
	if err := t.decodeCursor(ctx, a.Cursor, &state); err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	if status := toolSearchValidateCursorState(
		&state, query, a.Mode, limit, t.scope.service.now().UTC(),
	); status != "" {
		return toolFailure(status)
	}
	authDigest, err := toolSearchAuthDigest(state.Targets, live)
	if err != nil || authDigest != state.AuthDigest {
		return toolFailure("resource_unavailable")
	}

	if a.KBIDs != nil {
		if len(a.KBIDs) == 0 {
			return toolFailure("resource_unavailable")
		}
		inputTargets, inputModes, resolveErr := t.toolSearchResolveLibraryHandles(ctx, live, a.KBIDs)
		if resolveErr != nil || !slices.Equal(inputTargets, state.Targets) {
			return toolFailure("resource_unavailable")
		}
		for kbID, handleMode := range inputModes {
			if handleMode != "" && !toolSearchCursorHandleModeAllowed(handleMode, live[kbID], state) {
				return toolFailure("resource_unavailable")
			}
		}
	}
	if len(a.DocumentIDs) > 0 {
		refs, resolveErr := t.toolSearchResolveDocumentHandles(ctx, live, a.DocumentIDs)
		if resolveErr != nil {
			return toolFailure("resource_unavailable")
		}
		documentIDs := make([]string, 0, len(refs))
		allowedTargets := make(map[string]struct{}, len(state.Targets))
		for _, kbID := range state.Targets {
			allowedTargets[kbID] = struct{}{}
		}
		for _, ref := range refs {
			if _, allowed := allowedTargets[ref.kbID]; !allowed {
				return toolFailure("resource_unavailable")
			}
			documentIDs = append(documentIDs, ref.documentID)
		}
		sort.Strings(documentIDs)
		if !state.Filtered || !slices.Equal(documentIDs, state.DocumentIDs) {
			return toolFailure("resource_unavailable")
		}
	} else if state.Filtered {
		return toolFailure("resource_unavailable")
	}

	for _, mode := range state.Modes {
		lib, ok := live[mode.KBID]
		if !ok || !lib.Capability.AllowsAction(ToolActionSearchKnowledge) ||
			!lib.Capability.AllowsMode(mode.ModeUsed) ||
			(state.Mode != "" && !lib.Capability.AllowsMode(state.Mode)) {
			return toolFailure("resource_unavailable")
		}
	}
	whitelist, scopeDigest, err := t.toolSearchLoadWhitelist(
		ctx, live, state.Targets, state.DocumentIDs, state.Filtered,
	)
	if err != nil {
		status := toolSearchErrorStatus(err)
		if status == "scope_too_large" || status == "resource_unavailable" {
			return toolFailure("resource_unavailable")
		}
		return toolFailure(status)
	}
	if scopeDigest != state.ScopeDigest || whitelist.empty() {
		return toolFailure("resource_unavailable")
	}
	handles, err := t.toolSearchIssueLibraryHandles(ctx, state.Targets)
	if err != nil {
		return toolFailure(toolSearchErrorStatus(err))
	}
	return t.toolSearchRenderPage(ctx, live, whitelist, handles, &state, nil)
}

func (t *ToolSession) toolSearchInitialSelection(
	ctx context.Context,
	live map[string]ToolLibrary,
	a searchArguments,
) (toolSearchSelection, error) {
	selection := toolSearchSelection{handleModes: make(map[string]string)}
	if a.KBIDs != nil && len(a.KBIDs) == 0 {
		selection.emptyRequest = true
		return selection, nil
	}
	var libraryTargets []string
	if a.KBIDs != nil {
		targets, modes, err := t.toolSearchResolveLibraryHandles(ctx, live, a.KBIDs)
		if err != nil {
			return toolSearchSelection{}, err
		}
		libraryTargets = targets
		selection.handleModes = modes
	}
	var refs []toolSearchDocumentRef
	if len(a.DocumentIDs) > 0 {
		var err error
		refs, err = t.toolSearchResolveDocumentHandles(ctx, live, a.DocumentIDs)
		if err != nil {
			return toolSearchSelection{}, err
		}
		selection.filtered = true
		selection.documents = make([]string, 0, len(refs))
		for _, ref := range refs {
			selection.documents = append(selection.documents, ref.documentID)
		}
		sort.Strings(selection.documents)
	}
	if a.KBIDs != nil {
		selection.targets = libraryTargets
		for _, ref := range refs {
			if !slices.Contains(selection.targets, ref.kbID) {
				return toolSearchSelection{}, toolResourceUnavailable()
			}
		}
		if len(selection.targets) > toolSearchMaxLibraries {
			return toolSearchSelection{}, scopeTooLarge()
		}
		return selection, nil
	}
	if len(refs) > 0 {
		targetSet := make(map[string]struct{}, len(refs))
		for _, ref := range refs {
			targetSet[ref.kbID] = struct{}{}
		}
		for kbID := range targetSet {
			selection.targets = append(selection.targets, kbID)
		}
		sort.Strings(selection.targets)
		if len(selection.targets) > toolSearchMaxLibraries {
			return toolSearchSelection{}, scopeTooLarge()
		}
		return selection, nil
	}
	for kbID, library := range live {
		if _, searchable := retrievalLevelForLibrary(library); searchable {
			selection.targets = append(selection.targets, kbID)
		}
	}
	sort.Strings(selection.targets)
	if len(selection.targets) > toolSearchMaxLibraries {
		return toolSearchSelection{}, scopeTooLarge()
	}
	return selection, nil
}

func (t *ToolSession) toolSearchResolveLibraryHandles(
	ctx context.Context,
	live map[string]ToolLibrary,
	handles []string,
) ([]string, map[string]string, error) {
	targetSet := make(map[string]struct{}, len(handles))
	handleModes := make(map[string]string, len(handles))
	for _, token := range handles {
		handle, err := t.scope.ResolveHandle(ctx, token)
		if err != nil {
			return nil, nil, err
		}
		if handle.Kind != ToolHandleLibrary || handle.KBID == "" || handle.DocumentID != "" || handle.ChunkID != "" {
			return nil, nil, toolResourceUnavailable()
		}
		library, ok := live[handle.KBID]
		if !ok || library.KBID() != handle.KBID {
			return nil, nil, toolResourceUnavailable()
		}
		if _, searchable := retrievalLevelForLibrary(library); !searchable {
			return nil, nil, toolResourceUnavailable()
		}
		targetSet[handle.KBID] = struct{}{}
		if handle.Mode != "" {
			if !isKnownToolMode(handle.Mode) {
				return nil, nil, toolResourceUnavailable()
			}
			if existing := handleModes[handle.KBID]; existing != "" && existing != handle.Mode {
				return nil, nil, toolResourceUnavailable()
			}
			handleModes[handle.KBID] = handle.Mode
		}
	}
	targets := make([]string, 0, len(targetSet))
	for kbID := range targetSet {
		targets = append(targets, kbID)
	}
	sort.Strings(targets)
	return targets, handleModes, nil
}

func (t *ToolSession) toolSearchResolveDocumentHandles(
	ctx context.Context,
	live map[string]ToolLibrary,
	handles []string,
) ([]toolSearchDocumentRef, error) {
	seen := make(map[string]struct{}, len(handles))
	refs := make([]toolSearchDocumentRef, 0, len(handles))
	for _, token := range handles {
		handle, err := t.scope.ResolveHandle(ctx, token)
		if err != nil {
			return nil, err
		}
		if handle.Kind != ToolHandleDocument || handle.KBID == "" || handle.DocumentID == "" || handle.ChunkID != "" {
			return nil, toolResourceUnavailable()
		}
		library, ok := live[handle.KBID]
		if !ok || library.KBID() != handle.KBID {
			return nil, toolResourceUnavailable()
		}
		if _, searchable := retrievalLevelForLibrary(library); !searchable {
			return nil, toolResourceUnavailable()
		}
		key := handle.KBID + "\x00" + handle.DocumentID
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		refs = append(refs, toolSearchDocumentRef{kbID: handle.KBID, documentID: handle.DocumentID})
	}
	return refs, nil
}

func toolSearchSelectModes(
	live map[string]ToolLibrary,
	selection toolSearchSelection,
	requested string,
) ([]toolSearchModeState, map[string]int, error) {
	states := make([]toolSearchModeState, 0, len(selection.targets))
	lookup := make(map[string]int, len(selection.targets))
	for _, kbID := range selection.targets {
		library, ok := live[kbID]
		if !ok {
			return nil, nil, toolResourceUnavailable()
		}
		mode, err := toolSearchChooseMode(library, requested, selection.handleModes[kbID])
		if err != nil {
			return nil, nil, err
		}
		state := toolSearchModeState{KBID: kbID, ModeUsed: mode, Rerank: toolSearchRerankDisabled}
		lookup[kbID] = len(states)
		states = append(states, state)
	}
	return states, lookup, nil
}

func toolSearchChooseMode(library ToolLibrary, requested, handleMode string) (string, error) {
	if handleMode != "" {
		if requested != "" && requested != handleMode {
			return "", toolResourceUnavailable()
		}
		if !isKnownToolMode(handleMode) || !library.Capability.AllowsMode(handleMode) {
			return "", toolResourceUnavailable()
		}
		return handleMode, nil
	}
	if requested != "" {
		if !library.Capability.AllowsMode(requested) {
			return "", errToolSearchModeUnavailable
		}
		return requested, nil
	}
	if library.Capability.AllowsMode(ToolModeHybrid) {
		return ToolModeHybrid, nil
	}
	if len(library.Capability.AvailableModes) == 1 && library.Capability.AllowsMode(ToolModeLiteral) {
		return ToolModeLiteral, nil
	}
	if library.Capability.DefaultMode != "" && library.Capability.AllowsMode(library.Capability.DefaultMode) {
		return library.Capability.DefaultMode, nil
	}
	for _, mode := range toolModeOrder {
		if library.Capability.AllowsMode(mode) {
			return mode, nil
		}
	}
	return "", errToolSearchModeUnavailable
}

func toolSearchLibraryWantsRerank(library ToolLibrary, mode string) bool {
	if mode == ToolModeLiteral || !library.RerankAllowed() || toolSearchLibraryExcerptOnly(library) {
		return false
	}
	return true
}

// Reranking runs before per-document excerpt windows and redaction are applied.
// Never send excerpt-only material to the reranker.
func toolSearchLibraryExcerptOnly(library ToolLibrary) bool {
	return library.Capability.ReadScope != ToolReadScopeContext ||
		library.Capability.OutputPolicy.ExcerptOnlyEnabled() ||
		!library.Library.Access.Level.AtLeast(LevelRead)
}

func toolSearchAuthDigest(targets []string, live map[string]ToolLibrary) (string, error) {
	type authLibrary struct {
		KBID             string   `json:"k"`
		TenantID         uint64   `json:"t"`
		Type             string   `json:"y"`
		Level            string   `json:"l"`
		Watermark        bool     `json:"w"`
		Reshare          bool     `json:"s"`
		ReadScope        string   `json:"r"`
		Classification   string   `json:"cl"`
		Spaces           []string `json:"sp"`
		Availability     string   `json:"a"`
		DefaultMode      string   `json:"dm"`
		AllowedActions   []string `json:"aa"`
		AvailableModes   []string `json:"am"`
		AllowRerank      bool     `json:"ar"`
		GrantID          string   `json:"gid"`
		GrantKind        string   `json:"gk"`
		GrantTenantID    uint64   `json:"gt"`
		GrantActions     []string `json:"ga"`
		GrantModes       []string `json:"gm"`
		ExcerptOnly      bool     `json:"eo"`
		WatermarkPolicy  bool     `json:"wp"`
		PrintRestricted  bool     `json:"pr"`
		OriginalDelivery bool     `json:"od"`
		HasVector        bool     `json:"hv"`
		Vector           bool     `json:"v"`
		HasKeyword       bool     `json:"hk"`
		Keyword          bool     `json:"kw"`
	}
	rows := make([]authLibrary, 0, len(targets))
	for _, kbID := range targets {
		library, ok := live[kbID]
		if !ok || library.KBID() != kbID {
			return "", toolResourceUnavailable()
		}
		if _, searchable := retrievalLevelForLibrary(library); !searchable {
			return "", toolResourceUnavailable()
		}
		actions := append([]string(nil), library.Capability.AllowedActions...)
		modes := append([]string(nil), library.Capability.AvailableModes...)
		grantActions := append([]string(nil), library.Grant.Actions...)
		grantModes := append([]string(nil), library.Grant.Modes...)
		spaces := append([]string(nil), library.Capability.Spaces...)
		sort.Strings(actions)
		sort.Strings(modes)
		sort.Strings(grantActions)
		sort.Strings(grantModes)
		sort.Strings(spaces)
		row := authLibrary{
			KBID:             kbID,
			TenantID:         library.Library.TenantID,
			Type:             library.Library.Type,
			Level:            string(library.Library.Access.Level),
			Watermark:        library.Library.Access.Watermark,
			Reshare:          library.Library.Access.Reshare,
			ReadScope:        library.Capability.ReadScope,
			Classification:   library.Capability.Classification,
			Spaces:           spaces,
			Availability:     library.Capability.Availability,
			DefaultMode:      library.Capability.DefaultMode,
			AllowedActions:   actions,
			AvailableModes:   modes,
			AllowRerank:      library.Grant.AllowRerank,
			GrantID:          library.Grant.GrantID,
			GrantKind:        library.Grant.Kind,
			GrantTenantID:    library.Grant.TenantID,
			GrantActions:     grantActions,
			GrantModes:       grantModes,
			ExcerptOnly:      library.Capability.OutputPolicy.ExcerptOnlyEnabled(),
			WatermarkPolicy:  library.Capability.OutputPolicy.WatermarkEnabled(),
			PrintRestricted:  library.Capability.OutputPolicy.PrintRestrictedEnabled(),
			OriginalDelivery: library.Capability.OutputPolicy.OriginalDeliveryEnabled(),
		}
		if library.Capability.IndexingStrategy != nil {
			row.HasVector = library.Capability.IndexingStrategy.Vector != nil
			if row.HasVector {
				row.Vector = *library.Capability.IndexingStrategy.Vector
			}
			row.HasKeyword = library.Capability.IndexingStrategy.Keyword != nil
			if row.HasKeyword {
				row.Keyword = *library.Capability.IndexingStrategy.Keyword
			}
		}
		rows = append(rows, row)
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return "", err
	}
	return toolSearchDigestBytes(encoded), nil
}

// Re-resolve the live projection so a model call cannot use stale grants or
// output policy captured before the search started.
func (t *ToolSession) toolSearchVerifiedLibraries(
	ctx context.Context,
	targets []string,
	expectedAuthDigest string,
) (map[string]ToolLibrary, error) {
	live, err := t.libraries(ctx)
	if err != nil {
		return nil, err
	}
	digest, err := toolSearchAuthDigest(targets, live)
	if err != nil {
		return nil, err
	}
	if digest != expectedAuthDigest {
		return nil, toolResourceUnavailable()
	}
	return live, nil
}

func (t *ToolSession) toolSearchLoadWhitelist(
	ctx context.Context,
	live map[string]ToolLibrary,
	targets, filterDocuments []string,
	filtered bool,
) (toolSearchWhitelist, string, error) {
	service := t.scope.service
	if service.search == nil || service.search.documents == nil {
		return toolSearchWhitelist{}, "", toolResourceUnavailable()
	}
	scopes := make([]types.KnowledgeSearchScope, 0, len(targets))
	for _, kbID := range targets {
		library, ok := live[kbID]
		if !ok || library.KBID() != kbID {
			return toolSearchWhitelist{}, "", toolResourceUnavailable()
		}
		scopes = append(scopes, types.KnowledgeSearchScope{
			TenantID: library.Library.TenantID,
			KBID:     kbID,
		})
	}
	documents, hasMore, total, err := service.search.documents.SearchKnowledgeForScopes(
		ctx, scopes, "", 0, maxRetrievalDocuments, nil,
	)
	if err != nil {
		return toolSearchWhitelist{}, "", err
	}
	if hasMore || total > int64(maxRetrievalDocuments) || len(documents) > maxRetrievalDocuments {
		return toolSearchWhitelist{}, "", scopeTooLarge()
	}
	expectedTenants := toolSearchExpectedTenants(targets, live)
	type catalogDocument struct {
		kbID     string
		revision int
	}
	catalogAllowed := make(map[string]catalogDocument, len(documents))
	day := types.BankDay(service.now())
	for _, document := range documents {
		if document == nil || document.ID == "" || document.KnowledgeBaseID == "" {
			continue
		}
		tenantID, ok := expectedTenants[document.KnowledgeBaseID]
		if !ok || document.TenantID != tenantID {
			continue
		}
		if document.ParseStatus != types.ParseStatusCompleted || document.EnableStatus != "enabled" {
			continue
		}
		if !document.ReaderVisible(day) {
			continue
		}
		if document.DocumentRevision < 0 {
			return toolSearchWhitelist{}, "", toolResourceUnavailable()
		}
		catalogAllowed[document.ID] = catalogDocument{
			kbID:     document.KnowledgeBaseID,
			revision: document.DocumentRevision,
		}
	}

	type readyRow struct {
		ID               string `gorm:"column:id"`
		TenantID         uint64 `gorm:"column:tenant_id"`
		KnowledgeBaseID  string `gorm:"column:knowledge_base_id"`
		DocumentRevision int    `gorm:"column:document_revision"`
	}
	query := readyDocumentsQuery(service.db.WithContext(ctx), day, targets)
	if filtered && len(filterDocuments) > 0 {
		query = query.Where("k.id IN ?", filterDocuments)
	}
	var rows []readyRow
	if err := query.Select("k.id, k.tenant_id, k.knowledge_base_id, k.document_revision").
		Limit(maxRetrievalDocuments + 1).Scan(&rows).Error; err != nil {
		return toolSearchWhitelist{}, "", err
	}
	if len(rows) > maxRetrievalDocuments {
		return toolSearchWhitelist{}, "", scopeTooLarge()
	}
	whitelist := toolSearchWhitelist{byKB: make(map[string]map[string]int, len(targets))}
	foundFilter := make(map[string]struct{}, len(filterDocuments))
	for _, row := range rows {
		expectedTenant, ok := expectedTenants[row.KnowledgeBaseID]
		if !ok || row.TenantID != expectedTenant {
			continue
		}
		catalog, allowed := catalogAllowed[row.ID]
		if !allowed {
			continue
		}
		if catalog.kbID != row.KnowledgeBaseID || catalog.revision != row.DocumentRevision ||
			row.DocumentRevision < 0 {
			return toolSearchWhitelist{}, "", toolResourceUnavailable()
		}
		if whitelist.byKB[row.KnowledgeBaseID] == nil {
			whitelist.byKB[row.KnowledgeBaseID] = make(map[string]int)
		}
		whitelist.byKB[row.KnowledgeBaseID][row.ID] = row.DocumentRevision
		foundFilter[row.ID] = struct{}{}
	}
	if filtered {
		for _, documentID := range filterDocuments {
			if _, ok := foundFilter[documentID]; !ok {
				return toolSearchWhitelist{}, "", toolResourceUnavailable()
			}
		}
	}
	digest := toolSearchScopeDigest(targets, filtered, filterDocuments, whitelist)
	return whitelist, digest, nil
}

func toolSearchExpectedTenants(targets []string, live map[string]ToolLibrary) map[string]uint64 {
	expected := make(map[string]uint64, len(targets))
	for _, kbID := range targets {
		if library, ok := live[kbID]; ok {
			expected[kbID] = library.Library.TenantID
		}
	}
	return expected
}

func toolSearchScopeDigest(
	targets []string,
	filtered bool,
	filterDocuments []string,
	whitelist toolSearchWhitelist,
) string {
	type readyEntry struct {
		KBID       string `json:"k"`
		DocumentID string `json:"d"`
		Revision   int    `json:"r"`
	}
	entries := make([]readyEntry, 0)
	sortedTargets := append([]string(nil), targets...)
	sort.Strings(sortedTargets)
	for _, kbID := range sortedTargets {
		documents := whitelist.byKB[kbID]
		ids := make([]string, 0, len(documents))
		for documentID := range documents {
			ids = append(ids, documentID)
		}
		sort.Strings(ids)
		for _, documentID := range ids {
			entries = append(entries, readyEntry{
				KBID: kbID, DocumentID: documentID, Revision: documents[documentID],
			})
		}
	}
	sortedFilter := append([]string(nil), filterDocuments...)
	sort.Strings(sortedFilter)
	encoded, _ := json.Marshal(struct {
		Targets   []string     `json:"targets"`
		Filtered  bool         `json:"filtered"`
		Documents []string     `json:"documents,omitempty"`
		Ready     []readyEntry `json:"ready"`
	}{
		Targets: sortedTargets, Filtered: filtered, Documents: sortedFilter, Ready: entries,
	})
	return toolSearchDigestBytes(encoded)
}

func toolSearchDigestString(value string) string {
	return toolSearchDigestBytes([]byte(value))
}

func toolSearchDigestBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func toolSearchCursorDeadline(ctx context.Context, service *Service) time.Time {
	deadline := service.now().UTC().Add(DefaultToolHandleTTL)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.UTC().Before(deadline) {
		deadline = contextDeadline.UTC()
	}
	return deadline
}

func (t *ToolSession) toolSearchIssueLibraryHandles(
	ctx context.Context,
	targets []string,
) (map[string]string, error) {
	specs := make([]ToolHandleBatchItem, 0, len(targets))
	for _, kbID := range targets {
		specs = append(specs, ToolHandleBatchItem{Spec: ToolHandleSpec{
			Kind: ToolHandleLibrary,
			KBID: kbID,
		}})
	}
	issued, err := t.scope.IssueHandles(ctx, specs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(targets))
	for index, kbID := range targets {
		out[kbID] = issued[index].Token
	}
	return out, nil
}

func toolSearchResultWithModes(
	result ToolResult,
	modes []toolSearchModeState,
	handles map[string]string,
) ToolResult {
	result.Modes = make([]ToolModeResult, 0, len(modes))
	for _, mode := range modes {
		handle, ok := handles[mode.KBID]
		if !ok || handle == "" {
			continue
		}
		result.Modes = append(result.Modes, ToolModeResult{
			KBID:           handle,
			ModeUsed:       mode.ModeUsed,
			Rerank:         mode.Rerank,
			FallbackReason: mode.FallbackReason,
			Degraded:       mode.Degraded,
		})
	}
	return result
}

func (t *ToolSession) toolSearchPrepareRerank(ctx context.Context, settings retrievalPolicy) toolSearchRerankSetup {
	setup := toolSearchRerankSetup{wanted: true}
	service := t.scope.service
	if !settings.Rerank {
		setup.policyOff = true
		return setup
	}
	setup.threshold = settings.Threshold
	if service.models == nil {
		setup.fallbackReason = string(types.RerankOutcomeModelUnavailable)
		return setup
	}
	policy, err := service.readPolicy(ctx)
	if err != nil {
		setup.fallbackReason = "rerank_policy_unavailable"
		return setup
	}
	modelCtx := ctx
	if actor := t.scope.actor; actor.TenantID != 0 {
		modelCtx = types.WithExecutionTenant(ctx, actor.TenantID)
	}
	modelID, err := service.bankRerankID(modelCtx, policy.Defaults)
	if err != nil {
		setup.fallbackReason = string(types.RerankOutcomeModelUnavailable)
		return setup
	}
	if modelID == "" {
		setup.fallbackReason = string(types.RerankOutcomeNoModel)
		return setup
	}
	model, err := service.models.GetModelByID(modelCtx, modelID)
	if err != nil || model == nil || model.ID != modelID || !model.IsBuiltin ||
		model.Type != types.ModelTypeRerank || model.Status != types.ModelStatusActive {
		setup.fallbackReason = string(types.RerankOutcomeModelUnavailable)
		return setup
	}
	setup.modelID = modelID
	setup.valid = true
	return setup
}

func toolSearchBuildGroups(
	targets []string,
	live map[string]ToolLibrary,
	objects map[string]*types.KnowledgeBase,
	embeddingKeys map[string]string,
	modeStates []toolSearchModeState,
	modeByKB map[string]int,
	wantsRerank map[string]bool,
	whitelist toolSearchWhitelist,
) ([]toolSearchGroup, []ToolDiagnostic, bool) {
	groupsByKey := make(map[toolSearchGroupKey]*toolSearchGroup)
	diagnostics := make([]ToolDiagnostic, 0)
	missingLibrary := false
	for _, kbID := range targets {
		documents := whitelist.documentIDs(kbID)
		if len(documents) == 0 {
			continue
		}
		library, ok := live[kbID]
		if !ok || library.KBID() != kbID {
			missingLibrary = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				kbID, "", "", toolSearchReasonLibraryMissing, 0, nil, nil,
			))
			continue
		}
		mode := modeStates[modeByKB[kbID]].ModeUsed
		if mode == ToolModeLiteral {
			continue
		}
		object := objects[kbID]
		if object == nil || object.ID != kbID || object.TenantID != library.Library.TenantID {
			missingLibrary = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				kbID, "", "", toolSearchReasonLibraryMissing, 0, nil, nil,
			))
			continue
		}
		wanted := wantsRerank[kbID]
		fallbackKeyword := mode == ToolModeHybrid && library.Capability.AllowsMode(ToolModeKeyword)
		fallbackSemantic := mode == ToolModeHybrid && library.Capability.AllowsMode(ToolModeSemantic)
		key := toolSearchGroupKey{
			tenantID:         library.Library.TenantID,
			embedding:        embeddingKeys[kbID],
			mode:             mode,
			wantsRerank:      wanted,
			readScope:        library.Capability.ReadScope,
			excerptOnly:      library.Capability.OutputPolicy.ExcerptOnlyEnabled(),
			watermark:        library.Capability.OutputPolicy.WatermarkEnabled(),
			printRestricted:  library.Capability.OutputPolicy.PrintRestrictedEnabled(),
			originalDelivery: library.Capability.OutputPolicy.OriginalDeliveryEnabled(),
			fallbackKeyword:  fallbackKeyword,
			fallbackSemantic: fallbackSemantic,
		}
		if key.embedding == "" {
			key.embedding = object.EmbeddingModelID
		}
		group := groupsByKey[key]
		if group == nil {
			group = &toolSearchGroup{key: key}
			groupsByKey[key] = group
		}
		group.kbIDs = append(group.kbIDs, kbID)
		group.documents = append(group.documents, documents...)
	}
	groups := make([]toolSearchGroup, 0, len(groupsByKey))
	for _, group := range groupsByKey {
		sort.Strings(group.kbIDs)
		sort.Strings(group.documents)
		group.primaryKBID = group.kbIDs[0]
		group.fallbackAllowed = group.key.mode == ToolModeHybrid &&
			(group.key.fallbackKeyword || group.key.fallbackSemantic)
		groups = append(groups, *group)
	}
	sort.Slice(groups, func(left, right int) bool {
		a, b := groups[left].key, groups[right].key
		if a.tenantID != b.tenantID {
			return a.tenantID < b.tenantID
		}
		if a.embedding != b.embedding {
			return a.embedding < b.embedding
		}
		if a.mode != b.mode {
			return slices.Index(toolModeOrder, a.mode) < slices.Index(toolModeOrder, b.mode)
		}
		if a.wantsRerank != b.wantsRerank {
			return !a.wantsRerank
		}
		if a.readScope != b.readScope {
			return a.readScope < b.readScope
		}
		if a.excerptOnly != b.excerptOnly {
			return !a.excerptOnly
		}
		if a.watermark != b.watermark {
			return !a.watermark
		}
		if a.printRestricted != b.printRestricted {
			return !a.printRestricted
		}
		if a.originalDelivery != b.originalDelivery {
			return !a.originalDelivery
		}
		if a.fallbackKeyword != b.fallbackKeyword {
			return !a.fallbackKeyword
		}
		if a.fallbackSemantic != b.fallbackSemantic {
			return !a.fallbackSemantic
		}
		return groups[left].primaryKBID < groups[right].primaryKBID
	})
	return groups, diagnostics, missingLibrary
}

func toolSearchSearchParams(
	query, mode string,
	group toolSearchGroup,
	rerank *types.RerankOptions,
) types.SearchParams {
	params := types.SearchParams{
		QueryText:             query,
		MatchCount:            group.matchCount,
		KnowledgeBaseIDs:      append([]string(nil), group.kbIDs...),
		KnowledgeIDs:          append([]string(nil), group.documents...),
		SkipContextEnrichment: true,
		DisableKeywordsMatch:  mode == ToolModeSemantic,
		DisableVectorMatch:    mode == ToolModeKeyword,
		Rerank:                rerank,
	}
	return params
}

func toolSearchRerankOptions(
	setup toolSearchRerankSetup,
	wanted bool,
	topK int,
) *types.RerankOptions {
	if !wanted || setup.policyOff || !setup.valid {
		return nil
	}
	enabled := true
	threshold := setup.threshold
	return &types.RerankOptions{
		Enabled:   &enabled,
		ModelID:   setup.modelID,
		TopK:      topK,
		Threshold: &threshold,
	}
}

func (t *ToolSession) toolSearchPublicCall(
	ctx context.Context,
	group toolSearchGroup,
	mode, query string,
	options *types.RerankOptions,
) ([]*types.SearchResult, *types.RerankDiagnostics, error) {
	service := t.scope.service
	params := toolSearchSearchParams(query, mode, group, options)
	callCtx := types.WithReaderVisibility(ctx)
	if options != nil {
		result, err := service.search.libraries.HybridSearchWithRerank(callCtx, group.primaryKBID, params)
		if err != nil {
			return nil, nil, err
		}
		if result == nil {
			return nil, nil, nil
		}
		return result.Results, result.Meta.Rerank, nil
	}
	results, err := service.search.libraries.HybridSearch(callCtx, group.primaryKBID, params)
	return results, nil, err
}

func (t *ToolSession) toolSearchExecuteGroup(
	ctx context.Context,
	group toolSearchGroup,
	query string,
	setup toolSearchRerankSetup,
) toolSearchGroupOutcome {
	options := toolSearchRerankOptions(setup, group.key.wantsRerank, group.topK)
	results, rerankDiag, err := t.toolSearchPublicCall(ctx, group, group.key.mode, query, options)
	if err == nil {
		rerank, rerankReason, degraded := toolSearchRerankOutcome(
			setup, group.key.wantsRerank, options != nil, rerankDiag,
		)
		return toolSearchGroupOutcome{
			results:        results,
			modeUsed:       group.key.mode,
			rerank:         rerank,
			fallbackReason: rerankReason,
			degraded:       degraded,
			capped:         len(results) >= group.matchCount,
		}
	}
	if !group.fallbackAllowed || toolSearchTerminalGroupError(ctx, err) {
		return toolSearchGroupOutcome{modeUsed: group.key.mode, err: err}
	}

	lastErr := err
	channelReason := "hybrid_channel_unavailable"
	tryMode := func(mode string) ([]*types.SearchResult, *types.RerankDiagnostics, error) {
		return t.toolSearchPublicCall(ctx, group, mode, query, options)
	}

	if group.key.fallbackKeyword && !toolSearchTerminalGroupError(ctx, lastErr) {
		keywordResults, keywordDiag, keywordErr := tryMode(ToolModeKeyword)
		if keywordErr == nil {
			rerank, rerankReason, _ := toolSearchRerankOutcome(
				setup, group.key.wantsRerank, options != nil, keywordDiag,
			)
			return toolSearchGroupOutcome{
				results:        keywordResults,
				modeUsed:       ToolModeKeyword,
				rerank:         rerank,
				fallbackReason: toolSearchCombineReasons(channelReason, rerankReason),
				degraded:       true,
				capped:         len(keywordResults) >= group.matchCount,
			}
		}
		lastErr = keywordErr
		if !toolSearchTerminalGroupError(ctx, keywordErr) {
			channelReason = toolSearchCombineReasons(channelReason, "keyword_channel_unavailable")
		}
	}
	if group.key.fallbackSemantic && !toolSearchTerminalGroupError(ctx, lastErr) {
		semanticResults, semanticDiag, semanticErr := tryMode(ToolModeSemantic)
		if semanticErr == nil {
			rerank, rerankReason, _ := toolSearchRerankOutcome(
				setup, group.key.wantsRerank, options != nil, semanticDiag,
			)
			return toolSearchGroupOutcome{
				results:        semanticResults,
				modeUsed:       ToolModeSemantic,
				rerank:         rerank,
				fallbackReason: toolSearchCombineReasons(channelReason, rerankReason),
				degraded:       true,
				capped:         len(semanticResults) >= group.matchCount,
			}
		}
		lastErr = semanticErr
	}
	return toolSearchGroupOutcome{modeUsed: group.key.mode, err: lastErr}
}

func toolSearchTerminalGroupError(ctx context.Context, err error) bool {
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalid) {
		return true
	}
	switch toolSearchErrorStatus(err) {
	case "resource_unavailable", "scope_too_large", "invalid_argument":
		return true
	default:
		return false
	}
}

func toolSearchRerankOutcome(
	setup toolSearchRerankSetup,
	wantsRerank bool,
	called bool,
	diagnostics *types.RerankDiagnostics,
) (string, string, bool) {
	if !wantsRerank {
		return toolSearchRerankDisabled, "", false
	}
	if setup.policyOff {
		return toolSearchRerankDisabled, "", false
	}
	if !setup.valid {
		return toolSearchRerankFallback, setup.fallbackReason, true
	}
	if !called {
		return toolSearchRerankFallback, "rerank_not_called", true
	}
	if diagnostics == nil {
		return toolSearchRerankFallback, "missing_diagnostics", true
	}
	switch diagnostics.Outcome {
	case types.RerankOutcomeOK:
		if diagnostics.Applied {
			return toolSearchRerankApplied, "", false
		}
		return toolSearchRerankFallback, "not_applied", true
	case types.RerankOutcomeThresholdDegraded:
		return toolSearchRerankApplied, string(diagnostics.Outcome), true
	case types.RerankOutcomeFallbackTop1:
		return toolSearchRerankApplied, string(diagnostics.Outcome), true
	case types.RerankOutcomeAllBelowThreshold:
		return toolSearchRerankApplied, string(diagnostics.Outcome), false
	case types.RerankOutcomeDisabled:
		return toolSearchRerankDisabled, string(diagnostics.Outcome), true
	case types.RerankOutcomeNoCandidates:
		return toolSearchRerankEmpty, string(diagnostics.Outcome), false
	case types.RerankOutcomeModelError, types.RerankOutcomeModelUnavailable, types.RerankOutcomeNoModel:
		return toolSearchRerankFallback, string(diagnostics.Outcome), true
	default:
		if diagnostics.Applied {
			return toolSearchRerankApplied, string(diagnostics.Outcome), diagnostics.Outcome != types.RerankOutcomeOK
		}
		return toolSearchRerankFallback, string(diagnostics.Outcome), true
	}
}

func toolSearchRerankSetupStatus(
	setup toolSearchRerankSetup,
	wantsRerank bool,
) (string, string, bool) {
	if !wantsRerank || setup.policyOff {
		return toolSearchRerankDisabled, "", false
	}
	if !setup.valid {
		return toolSearchRerankFallback, setup.fallbackReason, true
	}
	return toolSearchRerankNotApplied, "", true
}

func toolSearchCombineReasons(primary, secondary string) string {
	switch {
	case primary == "":
		return secondary
	case secondary == "":
		return primary
	default:
		return primary + "," + secondary
	}
}

func toolSearchHitScores(hit *types.SearchResult) (*float64, *float64) {
	if hit == nil {
		return nil, nil
	}
	var baseScore, modelScore *float64
	if value, ok := hit.Metadata["base_score"]; ok {
		if parsed, err := strconv.ParseFloat(value, 64); err == nil && toolSearchFinite(parsed) {
			baseScore = &parsed
		}
	}
	if value, ok := hit.Metadata["model_score"]; ok {
		if parsed, err := strconv.ParseFloat(value, 64); err == nil && toolSearchFinite(parsed) {
			modelScore = &parsed
		}
	}
	if baseScore == nil && toolSearchFinite(hit.Score) {
		score := hit.Score
		baseScore = &score
	}
	return baseScore, modelScore
}

func toolSearchExtractGroupResults(
	group toolSearchGroup,
	results []*types.SearchResult,
	whitelist toolSearchWhitelist,
	perKB map[string][]toolSearchSeed,
	seenChunks map[string]struct{},
	diagnostics *[]ToolDiagnostic,
) (bool, bool) {
	partial := false
	capped := len(results) >= group.matchCount
	for index, hit := range results {
		if hit == nil {
			*diagnostics = append(*diagnostics, toolSearchDiagnostic(
				"", "", "", toolSearchReasonInvalid, index+1, nil, nil,
			))
			partial = true
			continue
		}
		score, rerankScore := toolSearchHitScores(hit)
		kbID, documentID, chunkID := hit.KnowledgeBaseID, hit.KnowledgeID, hit.ID
		if kbID == "" || documentID == "" || chunkID == "" {
			*diagnostics = append(*diagnostics, toolSearchDiagnostic(
				kbID, documentID, chunkID, toolSearchReasonInvalid, index+1, score, rerankScore,
			))
			partial = true
			continue
		}
		if !slices.Contains(group.kbIDs, kbID) {
			*diagnostics = append(*diagnostics, toolSearchDiagnostic(
				kbID, documentID, chunkID, toolSearchReasonForeign, index+1, score, rerankScore,
			))
			partial = true
			continue
		}
		documentRevision, allowed := whitelist.revision(kbID, documentID)
		if !allowed {
			*diagnostics = append(*diagnostics, toolSearchDiagnostic(
				kbID, documentID, chunkID, toolSearchReasonScopeRejected, index+1, score, rerankScore,
			))
			partial = true
			continue
		}
		chunkKey := kbID + "\x00" + chunkID
		if _, duplicate := seenChunks[chunkKey]; duplicate {
			*diagnostics = append(*diagnostics, toolSearchDiagnostic(
				kbID, documentID, chunkID, toolSearchReasonDuplicate, index+1, score, rerankScore,
			))
			continue
		}
		if hit.ChunkType != "" && hit.ChunkType != types.ChunkTypeText {
			*diagnostics = append(*diagnostics, toolSearchDiagnostic(
				kbID, documentID, chunkID, toolSearchReasonNonBody, index+1, score, rerankScore,
			))
			continue
		}
		seenChunks[chunkKey] = struct{}{}
		perKB[kbID] = append(perKB[kbID], toolSearchSeed{
			kbID:             kbID,
			documentID:       documentID,
			documentRevision: documentRevision,
			chunkID:          chunkID,
			chunkRevision:    hit.ContentRevision,
			groupRank:        index + 1,
			score:            toolSearchCloneScore(score),
			rerankScore:      toolSearchCloneScore(rerankScore),
		})
	}
	return capped, partial
}

func toolSearchRoundRobinSeeds(
	targets []string,
	perKB map[string][]toolSearchSeed,
) []toolSearchSeed {
	maxLength := 0
	for _, seeds := range perKB {
		if len(seeds) > maxLength {
			maxLength = len(seeds)
		}
	}
	result := make([]toolSearchSeed, 0, maxLength*len(targets))
	for index := 0; index < maxLength; index++ {
		for _, kbID := range targets {
			seeds := perKB[kbID]
			if index < len(seeds) {
				result = append(result, seeds[index])
			}
		}
	}
	return result
}

type toolSearchLiteralRow struct {
	ChunkID          string `gorm:"column:chunk_id"`
	DocumentID       string `gorm:"column:document_id"`
	KnowledgeBaseID  string `gorm:"column:knowledge_base_id"`
	TenantID         uint64 `gorm:"column:tenant_id"`
	ChunkIndex       int    `gorm:"column:chunk_index"`
	ContentRevision  int    `gorm:"column:content_revision"`
	DocumentRevision int    `gorm:"column:document_revision"`
	Content          string `gorm:"column:content"`
}

type toolSearchLiteralResult struct {
	seeds         []toolSearchSeed
	after         *toolSearchScanPosition
	done          bool
	nextGroupRank int
	truncated     bool
}

func (t *ToolSession) toolSearchScanLiteral(
	ctx context.Context,
	whitelist toolSearchWhitelist,
	targets, filterDocuments []string,
	filtered bool,
	query string,
	scan toolSearchLiteralScan,
	limit int,
) (toolSearchLiteralResult, error) {
	result := toolSearchLiteralResult{nextGroupRank: scan.NextGroupRank}
	if limit <= 0 || len(targets) == 0 {
		result.after = scan.After
		result.done = scan.Done
		return result, nil
	}
	service := t.scope.service
	pattern := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(query)
	db := service.db.WithContext(ctx)
	statement := readyDocumentsQuery(db, types.BankDay(service.now()), targets).
		Joins("JOIN chunks c ON "+readyRetrievalChunk).
		Where("c.chunk_type=?", types.ChunkTypeText).
		Where("LOWER(c.content) LIKE LOWER(?) ESCAPE '!'", "%"+pattern+"%")
	if filtered && len(filterDocuments) > 0 {
		statement = statement.Where("k.id IN ?", filterDocuments)
	}
	if scan.After != nil {
		after := scan.After
		statement = statement.Where(
			"(k.id>? OR (k.id=? AND (c.chunk_index>? OR (c.chunk_index=? AND c.id>?))))",
			after.DocumentID, after.DocumentID, after.ChunkIndex, after.ChunkIndex, after.ChunkID,
		)
	}
	var rows []toolSearchLiteralRow
	if err := statement.
		Select("c.id AS chunk_id, k.id AS document_id, k.knowledge_base_id, k.tenant_id, " +
			"c.chunk_index, c.content_revision, k.document_revision, c.content").
		Order("k.id ASC, c.chunk_index ASC, c.id ASC").
		Limit(toolSearchLiteralBatchRows + 1).
		Scan(&rows).Error; err != nil {
		return result, err
	}
	if len(rows) == 0 {
		result.after = nil
		result.done = true
		return result, nil
	}
	processedLimit := min(len(rows), toolSearchLiteralBatchRows)
	var lastPosition *toolSearchScanPosition
	for index := 0; index < processedLimit; index++ {
		row := rows[index]
		lastPosition = &toolSearchScanPosition{
			DocumentID: row.DocumentID,
			ChunkIndex: row.ChunkIndex,
			ChunkID:    row.ChunkID,
		}
		revision, allowed := whitelist.revision(row.KnowledgeBaseID, row.DocumentID)
		if !allowed || revision != row.DocumentRevision || row.TenantID == 0 || row.ContentRevision < 0 {
			continue
		}
		if _, _, ok := toolSearchFindFold(row.Content, query); !ok {
			continue
		}
		result.nextGroupRank++
		result.seeds = append(result.seeds, toolSearchSeed{
			kbID:             row.KnowledgeBaseID,
			documentID:       row.DocumentID,
			documentRevision: revision,
			chunkID:          row.ChunkID,
			chunkRevision:    row.ContentRevision,
			groupRank:        result.nextGroupRank,
		})
		if len(result.seeds) >= limit {
			done := index+1 == len(rows) && len(rows) <= toolSearchLiteralBatchRows
			if done {
				result.after = nil
				result.done = true
				result.truncated = false
				return result, nil
			}
			result.after = lastPosition
			result.done = false
			result.truncated = true
			return result, nil
		}
	}
	if len(rows) <= toolSearchLiteralBatchRows {
		result.after = nil
		result.done = true
		result.truncated = false
		return result, nil
	}
	result.after = lastPosition
	result.done = false
	result.truncated = true
	return result, nil
}

func toolSearchFindFold(text, needle string) (int, int, bool) {
	if needle == "" {
		return 0, 0, false
	}
	if index := strings.Index(text, needle); index >= 0 {
		start := utf8.RuneCountInString(text[:index])
		return start, start + utf8.RuneCountInString(needle), true
	}
	textRunes := []rune(text)
	needleRunes := []rune(needle)
	if len(needleRunes) == 0 || len(needleRunes) > len(textRunes) {
		return 0, 0, false
	}
	lowerText := make([]rune, len(textRunes))
	for index, char := range textRunes {
		lowerText[index] = unicode.ToLower(char)
	}
	lowerNeedle := make([]rune, len(needleRunes))
	for index, char := range needleRunes {
		lowerNeedle[index] = unicode.ToLower(char)
	}
	for index := 0; index+len(lowerNeedle) <= len(lowerText); index++ {
		matched := true
		for offset := range lowerNeedle {
			if lowerText[index+offset] != lowerNeedle[offset] {
				matched = false
				break
			}
		}
		if matched {
			return index, index + len(lowerNeedle), true
		}
	}
	return 0, 0, false
}

func toolSearchQueryFragments(query string) []string {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	seen := make(map[string]struct{})
	fragments := make([]string, 0, 16)
	add := func(value string) {
		if utf8.RuneCountInString(value) < 2 {
			return
		}
		if _, exists := seen[value]; exists {
			return
		}
		seen[value] = struct{}{}
		fragments = append(fragments, value)
	}
	add(query)
	runes := []rune(query)
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		token := runes[start:end]
		add(string(token))
		hasHan := false
		for _, char := range token {
			if unicode.Is(unicode.Han, char) {
				hasHan = true
				break
			}
		}
		if hasHan && len(token) > 4 {
			for index := 0; index+1 < len(token); index++ {
				add(string(token[index : index+2]))
			}
		}
		start = -1
	}
	for index, char := range runes {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			if start < 0 {
				start = index
			}
			continue
		}
		flush(index)
	}
	flush(len(runes))
	return fragments
}

func toolSearchSnippetRange(
	content, query string,
	literal bool,
	maxRunes int,
) (int, int, bool) {
	if strings.TrimSpace(content) == "" {
		return 0, 0, false
	}
	runes := []rune(content)
	total := len(runes)
	if total == 0 {
		return 0, 0, false
	}
	if maxRunes <= 0 {
		maxRunes = toolSearchSnippetRunes
	}
	if literal {
		if _, _, ok := toolSearchFindFold(content, query); !ok {
			return 0, 0, false
		}
	}
	if total <= maxRunes {
		return 0, total, true
	}
	hitStart, hitEnd := -1, -1
	if literal {
		if start, end, ok := toolSearchFindFold(content, query); ok {
			hitStart, hitEnd = start, end
		}
	} else if start, end, ok := toolSearchFindFold(content, query); ok {
		hitStart, hitEnd = start, end
	} else {
		bestStart := -1
		bestLength := -1
		for _, fragment := range toolSearchQueryFragments(query) {
			start, end, ok := toolSearchFindFold(content, fragment)
			if !ok {
				continue
			}
			if bestStart == -1 || start < bestStart || (start == bestStart && end-start > bestLength) {
				bestStart, bestLength = start, end-start
			}
		}
		if bestStart >= 0 {
			hitStart, hitEnd = bestStart, bestStart+bestLength
		}
	}
	if hitStart < 0 {
		return 0, maxRunes, true
	}
	contextBefore := max(1, maxRunes/5)
	start := max(0, hitStart-contextBefore)
	if hitEnd > start+maxRunes {
		start = max(0, hitEnd-maxRunes)
	}
	end := min(total, start+maxRunes)
	if end-start < maxRunes && start > 0 {
		start = max(0, end-maxRunes)
	}
	if end <= start {
		return 0, 0, false
	}
	return start, end, true
}

type toolSearchDocCacheEntry struct {
	doc *types.Knowledge
	err error
}

type toolSearchChunkCacheEntry struct {
	chunk *types.Chunk
	err   error
}

func (t *ToolSession) toolSearchRenderPage(
	ctx context.Context,
	live map[string]ToolLibrary,
	whitelist toolSearchWhitelist,
	handles map[string]string,
	state *toolSearchCursorState,
	diagnostics []ToolDiagnostic,
) ToolResult {
	service := t.scope.service
	modeByKB := make(map[string]toolSearchModeState, len(state.Modes))
	for _, mode := range state.Modes {
		modeByKB[mode.KBID] = mode
	}

	docCache := make(map[string]toolSearchDocCacheEntry)
	chunkCache := make(map[string]toolSearchChunkCacheEntry)
	items := make([]any, 0, state.Limit)
	usedRunes := 0
	localPartial := false
	localDependency := false
	localTruncated := false
	budgetExhausted := false
	ctxStopped := false
	scannedThisCall := false
	index := state.Offset
	passageCtx := context.WithValue(ctx, toolActionKey{}, ToolActionSearchKnowledge)

	for len(items) < state.Limit {
		if index >= len(state.Candidates) {
			if scannedThisCall || state.LiteralScan == nil || state.LiteralScan.Done || ctx.Err() != nil {
				break
			}
			if len(state.Candidates) > 0 {
				toolSearchCompactCursor(state, nil)
				index = 0
			}
			capacity := toolSearchSnapshotCapacity - len(state.Candidates)
			scanLimit := min(toolSearchLiteralSnapshotLimit, capacity)
			if scanLimit <= 0 {
				break
			}
			scanned, scanErr := t.toolSearchScanLiteral(
				ctx, whitelist, state.LiteralScan.Targets, state.DocumentIDs, state.Filtered,
				state.Query, *state.LiteralScan, scanLimit,
			)
			if scanErr != nil {
				localDependency = true
				localPartial = true
				if ctx.Err() != nil {
					ctxStopped = true
				}
				diagnostics = append(diagnostics, toolSearchDiagnostic(
					"", "", "", toolSearchReasonDependency, 0, nil, nil,
				))
				break
			}
			scannedThisCall = true
			state.LiteralScan.After = scanned.after
			state.LiteralScan.Done = scanned.done
			state.LiteralScan.NextGroupRank = scanned.nextGroupRank
			if scanned.truncated {
				state.PoolTruncated = true
			}
			if len(scanned.seeds) == 0 {
				continue
			}
			builder := newToolSearchSnapshotBuilder(state.Docs, state.Candidates)
			for _, seed := range scanned.seeds {
				if state.LiteralScan.NextRank <= 0 {
					state.LiteralScan.NextRank = len(builder.candidates) + 1
				}
				seed.rank = state.LiteralScan.NextRank
				state.LiteralScan.NextRank++
				builder.add(seed)
				diagnostics = append(diagnostics, toolSearchDiagnostic(
					seed.kbID, seed.documentID, seed.chunkID,
					toolSearchReasonGroupCandidate, seed.groupRank,
					seed.score, seed.rerankScore,
				))
			}
			state.Docs = builder.docs
			state.Candidates = builder.candidates
			state.Offset = 0
			index = 0
			continue
		}
		candidate := state.Candidates[index]
		if candidate.Doc < 0 || candidate.Doc >= len(state.Docs) {
			index++
			continue
		}
		docEntry := state.Docs[candidate.Doc]
		library, ok := live[docEntry.KBID]
		mode, modeOK := modeByKB[docEntry.KBID]
		if !ok || !modeOK || library.KBID() != docEntry.KBID ||
			!library.Capability.AllowsAction(ToolActionSearchKnowledge) ||
			!library.Capability.AllowsMode(mode.ModeUsed) ||
			(state.Mode != "" && !library.Capability.AllowsMode(state.Mode)) {
			localPartial = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				toolSearchReasonScopeRejected, candidate.Rank,
				candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		docKey := library.KBID() + "\x00" + docEntry.DocumentID
		docCached, cached := docCache[docKey]
		if !cached {
			doc, err := t.document(ctx, library, docEntry.DocumentID)
			docCached = toolSearchDocCacheEntry{doc: doc, err: err}
			docCache[docKey] = docCached
		}
		if docCached.err != nil {
			if ctx.Err() != nil {
				localDependency = true
				localPartial = true
				ctxStopped = true
				break
			}
			reason := toolSearchReasonChunkUnavailable
			if toolSearchProtectedError(docCached.err) {
				reason = toolSearchReasonScopeRejected
			} else {
				localDependency = true
			}
			localPartial = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				reason, candidate.Rank, candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		doc := docCached.doc
		if doc == nil || doc.ID != docEntry.DocumentID || doc.KnowledgeBaseID != library.KBID() ||
			doc.TenantID != library.Library.TenantID {
			localPartial = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				toolSearchReasonScopeRejected, candidate.Rank,
				candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		if doc.DocumentRevision != docEntry.Revision {
			localPartial = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				toolSearchReasonVersionChanged, candidate.Rank,
				candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		chunkCached, cached := chunkCache[candidate.ChunkID]
		if !cached {
			chunkCtx := types.WithExecutionTenant(ctx, library.Library.TenantID)
			chunk, err := t.chunks.GetChunkByID(chunkCtx, candidate.ChunkID)
			chunkCached = toolSearchChunkCacheEntry{chunk: chunk, err: err}
			chunkCache[candidate.ChunkID] = chunkCached
		}
		if chunkCached.err != nil {
			if ctx.Err() != nil {
				localDependency = true
				localPartial = true
				ctxStopped = true
				break
			}
			reason := toolSearchReasonChunkUnavailable
			if toolSearchProtectedError(chunkCached.err) {
				reason = toolSearchReasonStaleChunk
			} else {
				localDependency = true
			}
			localPartial = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				reason, candidate.Rank, candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		chunk := chunkCached.chunk
		if chunk == nil || !matchesSource(*chunk, *doc) ||
			chunk.TenantID != library.Library.TenantID || chunk.KnowledgeBaseID != library.KBID() ||
			chunk.KnowledgeID != doc.ID || chunk.ID != candidate.ChunkID ||
			chunk.ContentRevision != candidate.ChunkRevision || chunk.DeletedAt.Valid ||
			!chunk.IsEnabled || chunk.IndexStatus != "ready" {
			localPartial = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				toolSearchReasonStaleChunk, candidate.Rank,
				candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		if chunk.ChunkType != types.ChunkTypeText {
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				toolSearchReasonNonBody, candidate.Rank,
				candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		maxRunes := toolSearchSnippetRunes
		if toolSearchLibraryExcerptOnly(library) {
			maxRunes = SearchExcerptWindowLimit
		}
		start, end, ok := toolSearchSnippetRange(
			chunk.Content, state.Query, mode.ModeUsed == ToolModeLiteral, maxRunes,
		)
		if !ok {
			reason := toolSearchReasonEmptyChunk
			if mode.ModeUsed == ToolModeLiteral {
				reason = toolSearchReasonLiteralMiss
			}
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				reason, candidate.Rank,
				candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		if usedRunes+(end-start) > toolSearchMaxRunes {
			localTruncated = true
			break
		}
		item, err := t.passage(passageCtx, library, doc, chunk, start, end)
		if err != nil {
			if errors.Is(err, errToolBudget) {
				budgetExhausted = true
				localPartial = true
				localTruncated = true
				break
			}
			if errors.Is(err, ErrConflict) {
				localPartial = true
				diagnostics = append(diagnostics, toolSearchDiagnostic(
					docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
					toolSearchReasonExcerptConflict, candidate.Rank,
					candidate.Score, candidate.RerankScore,
				))
				index++
				continue
			}
			if toolSearchProtectedError(err) {
				localPartial = true
				diagnostics = append(diagnostics, toolSearchDiagnostic(
					docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
					toolSearchReasonScopeRejected, candidate.Rank,
					candidate.Score, candidate.RerankScore,
				))
				index++
				continue
			}
			if ctx.Err() != nil {
				localPartial = true
				localDependency = true
				ctxStopped = true
				break
			}
			localPartial = true
			localDependency = true
			diagnostics = append(diagnostics, toolSearchDiagnostic(
				docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
				toolSearchReasonChunkUnavailable, candidate.Rank,
				candidate.Score, candidate.RerankScore,
			))
			index++
			continue
		}
		if item == nil {
			localPartial = true
			localDependency = true
			index++
			continue
		}
		text, _ := item["text"].(string)
		textRunes := utf8.RuneCountInString(text)
		if textRunes == 0 {
			localPartial = true
			localDependency = true
			index++
			continue
		}
		usedRunes += textRunes
		if textRunes < end-start {
			localTruncated = true
		}
		item["rank"] = candidate.Rank
		items = append(items, item)
		diagnostics = append(diagnostics, toolSearchDiagnostic(
			docEntry.KBID, docEntry.DocumentID, candidate.ChunkID,
			toolSearchReasonSelected, candidate.Rank,
			candidate.Score, candidate.RerankScore,
		))
		index++
	}
	for position := index; position < len(state.Candidates); position++ {
		candidate := state.Candidates[position]
		if candidate.Doc < 0 || candidate.Doc >= len(state.Docs) {
			continue
		}
		doc := state.Docs[candidate.Doc]
		diagnostics = append(diagnostics, toolSearchDiagnostic(
			doc.KBID, doc.DocumentID, candidate.ChunkID,
			toolSearchReasonQueued, candidate.Rank,
			candidate.Score, candidate.RerankScore,
		))
	}

	remaining := index < len(state.Candidates)
	scanPending := state.LiteralScan != nil && !state.LiteralScan.Done
	hasMore := !budgetExhausted && !ctxStopped && ctx.Err() == nil && (remaining || scanPending)
	finalPartial := state.Partial || localPartial
	finalDependency := state.Dependency || localDependency
	finalTruncated := state.PoolTruncated || localTruncated
	if budgetExhausted {
		finalPartial = true
		finalTruncated = true
		hasMore = false
	}
	if hasMore && len(items) == 0 {
		finalPartial = true
	}

	var result ToolResult
	if len(items) == 0 {
		switch {
		case budgetExhausted:
			result = toolFailure("budget_exhausted")
		case finalDependency:
			result = toolFailure("dependency_unavailable")
		case finalPartial:
			result = toolFailure("partial")
		default:
			result = toolFailure("empty")
		}
	} else {
		result = toolSuccess(items)
		if finalPartial {
			result.Status = "partial"
		}
		if budgetExhausted {
			result.Status = "budget_exhausted"
			result.Message = "证据预算已用尽，仅返回已核准的片段。"
		}
	}
	result.Partial = finalPartial
	result.Truncated = finalTruncated
	result.Modes = toolSearchResultWithModes(ToolResult{}, state.Modes, handles).Modes
	result.Diagnostics = diagnostics

	if hasMore {
		nextState := *state
		nextState.Partial = finalPartial
		nextState.Dependency = finalDependency
		toolSearchRefreshCursorDeadline(&nextState, ctx, service)
		toolSearchCompactCursor(&nextState, state.Candidates[index:])
		token, err := t.cursor(ctx, &nextState)
		if err != nil {
			result.Status = "partial"
			result.Partial = true
			result.Truncated = true
			result.HasMore = false
			result.NextCursor = ""
			result.Message = "部分内容暂时无法续读，请按已核准片段收尾。"
			result.Diagnostics = append(result.Diagnostics, toolSearchDiagnostic(
				"", "", "", toolSearchReasonCursor, 0, nil, nil,
			))
			return result
		}
		result.HasMore = true
		result.NextCursor = token
	}
	return result
}

func toolSearchRefreshCursorDeadline(state *toolSearchCursorState, ctx context.Context, service *Service) {
	deadline := toolSearchCursorDeadline(ctx, service)
	if existing, err := time.Parse(time.RFC3339Nano, state.Deadline); err == nil && existing.Before(deadline) {
		deadline = existing
	}
	state.Deadline = deadline.Format(time.RFC3339Nano)
}

func toolSearchCompactCursor(
	state *toolSearchCursorState,
	remaining []toolSearchCursorCandidate,
) {
	state.Offset = 0
	if len(remaining) == 0 {
		state.Candidates = nil
		state.Docs = nil
		return
	}
	remap := make(map[int]int, len(state.Docs))
	docs := make([]toolSearchCursorDoc, 0, len(state.Docs))
	candidates := make([]toolSearchCursorCandidate, 0, len(remaining))
	for _, candidate := range remaining {
		if candidate.Doc < 0 || candidate.Doc >= len(state.Docs) {
			continue
		}
		newIndex, ok := remap[candidate.Doc]
		if !ok {
			newIndex = len(docs)
			remap[candidate.Doc] = newIndex
			docs = append(docs, state.Docs[candidate.Doc])
		}
		candidate.Doc = newIndex
		candidates = append(candidates, candidate)
	}
	state.Docs = docs
	state.Candidates = candidates
}

func toolSearchProtectedError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, ErrConflict) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) ||
		errors.Is(err, gorm.ErrRecordNotFound) || toolSearchAppReason(err) == "resource_unavailable"
}

func toolSearchAppReason(err error) string {
	if err == nil {
		return ""
	}
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr == nil {
		return ""
	}
	switch details := appErr.Details.(type) {
	case map[string]string:
		return details["reason"]
	case map[string]any:
		reason, _ := details["reason"].(string)
		return reason
	default:
		return ""
	}
}

func toolSearchErrorStatus(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errToolBudget) {
		return "budget_exhausted"
	}
	if errors.Is(err, errToolSearchModeUnavailable) {
		return "mode_unavailable"
	}
	if errors.Is(err, ErrInvalid) {
		return "invalid_argument"
	}
	if errors.Is(err, ErrForbidden) {
		return "resource_unavailable"
	}
	switch toolSearchAppReason(err) {
	case "resource_unavailable":
		return "resource_unavailable"
	case "retrieval_scope_too_large":
		return "scope_too_large"
	case "retrieval_scope_unavailable":
		return "dependency_unavailable"
	}
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) || errors.Is(err, gorm.ErrRecordNotFound) {
		return "resource_unavailable"
	}
	return "dependency_unavailable"
}

func toolSearchValidateCursorState(
	state *toolSearchCursorState,
	query, requestedMode string,
	limit int,
	now time.Time,
) string {
	if state == nil || state.Kind != toolSearchCursorKind || state.Version != toolSearchCursorVersion {
		return "resource_unavailable"
	}
	if state.Query != query || state.QueryDigest != toolSearchDigestString(query) ||
		state.Mode != requestedMode || state.Limit != limit {
		return "resource_unavailable"
	}
	if state.Deadline == "" {
		return "resource_unavailable"
	}
	deadline, err := time.Parse(time.RFC3339Nano, state.Deadline)
	if err != nil || !deadline.After(now) {
		return "resource_unavailable"
	}
	if len(state.Targets) == 0 || len(state.Targets) > toolSearchMaxLibraries ||
		!toolSearchSortedUnique(state.Targets) {
		return "resource_unavailable"
	}
	targetSet := make(map[string]struct{}, len(state.Targets))
	for _, kbID := range state.Targets {
		if !validToolIdentifier(kbID, 256) {
			return "resource_unavailable"
		}
		targetSet[kbID] = struct{}{}
	}
	if state.Filtered != (len(state.DocumentIDs) > 0) ||
		len(state.DocumentIDs) > toolSearchMaxDocuments ||
		!toolSearchSortedUnique(state.DocumentIDs) {
		return "resource_unavailable"
	}
	for _, documentID := range state.DocumentIDs {
		if !validToolIdentifier(documentID, 256) {
			return "resource_unavailable"
		}
	}
	if len(state.AuthDigest) != sha256.Size*2 || len(state.ScopeDigest) != sha256.Size*2 {
		return "resource_unavailable"
	}
	if len(state.Modes) != len(state.Targets) {
		return "resource_unavailable"
	}
	for index, mode := range state.Modes {
		if mode.KBID != state.Targets[index] || !isKnownToolMode(mode.ModeUsed) ||
			!toolSearchRerankStatusKnown(mode.Rerank) {
			return "resource_unavailable"
		}
	}
	if len(state.Docs) > toolSearchSnapshotCapacity || len(state.Candidates) > toolSearchSnapshotCapacity {
		return "resource_unavailable"
	}
	for _, doc := range state.Docs {
		if _, ok := targetSet[doc.KBID]; !ok || !validToolIdentifier(doc.DocumentID, 256) || doc.Revision < 0 {
			return "resource_unavailable"
		}
	}
	if state.Offset < 0 || state.Offset > len(state.Candidates) {
		return "resource_unavailable"
	}
	seen := make(map[string]struct{}, len(state.Candidates))
	for _, candidate := range state.Candidates {
		if candidate.Doc < 0 || candidate.Doc >= len(state.Docs) ||
			!validToolIdentifier(candidate.ChunkID, 256) ||
			candidate.ChunkRevision < 0 || candidate.GroupRank <= 0 || candidate.Rank <= 0 {
			return "resource_unavailable"
		}
		if candidate.Score != nil && !toolSearchFinite(*candidate.Score) {
			return "resource_unavailable"
		}
		if candidate.RerankScore != nil && !toolSearchFinite(*candidate.RerankScore) {
			return "resource_unavailable"
		}
		doc := state.Docs[candidate.Doc]
		key := doc.KBID + "\x00" + doc.DocumentID + "\x00" + candidate.ChunkID
		if _, duplicate := seen[key]; duplicate {
			return "resource_unavailable"
		}
		seen[key] = struct{}{}
	}
	if state.LiteralScan != nil {
		if len(state.LiteralScan.Targets) == 0 ||
			len(state.LiteralScan.Targets) > toolSearchMaxLibraries ||
			!toolSearchSortedUnique(state.LiteralScan.Targets) {
			return "resource_unavailable"
		}
		for _, kbID := range state.LiteralScan.Targets {
			if _, ok := targetSet[kbID]; !ok {
				return "resource_unavailable"
			}
		}
		if state.LiteralScan.NextGroupRank < 0 || state.LiteralScan.NextRank < 0 {
			return "resource_unavailable"
		}
		if !state.LiteralScan.Done {
			if state.LiteralScan.After == nil {
				if state.LiteralScan.NextGroupRank != 0 {
					return "resource_unavailable"
				}
			} else if !validToolIdentifier(state.LiteralScan.After.DocumentID, 256) ||
				state.LiteralScan.After.ChunkIndex < 0 ||
				!validToolIdentifier(state.LiteralScan.After.ChunkID, 256) {
				return "resource_unavailable"
			}
		}
	}
	return ""
}

func toolSearchRerankStatusKnown(status string) bool {
	switch status {
	case toolSearchRerankApplied, toolSearchRerankDisabled, toolSearchRerankFallback,
		toolSearchRerankEmpty, toolSearchRerankNotApplied:
		return true
	default:
		return false
	}
}

func toolSearchSortedUnique(values []string) bool {
	for index := 1; index < len(values); index++ {
		if values[index-1] >= values[index] {
			return false
		}
	}
	return true
}

func toolSearchCursorHandleModeAllowed(
	handleMode string,
	library ToolLibrary,
	state toolSearchCursorState,
) bool {
	if handleMode == "" {
		return true
	}
	if state.Mode != "" && handleMode == state.Mode {
		return true
	}
	for _, mode := range state.Modes {
		if mode.KBID == library.KBID() && mode.ModeUsed == handleMode {
			return true
		}
	}
	if defaultMode, err := toolSearchChooseMode(library, "", ""); err == nil && defaultMode == handleMode {
		return true
	}
	return false
}
