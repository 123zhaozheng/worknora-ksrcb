package bankspace

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	agentMemoryMaxTurns         = 3
	agentMemoryTTL              = 30 * time.Minute
	agentMemoryCleanupInterval  = time.Minute
	agentMemoryMaxEntries       = 1024
	agentMemoryMaxQuestionRunes = 512
	agentMemoryMaxTitleRunes    = 200
	agentMemoryMaxSources       = 12
	agentMemoryMaxCitations     = 12
	agentMemoryMaxSessionRunes  = 128
)

var agentMemoryHandleText = regexp.MustCompile(`(?i)\bth_[a-z0-9_-]{16,}\b`)

type agentMemory struct {
	mu          sync.Mutex
	entries     map[agentMemoryKey]*agentMemoryBucket
	nextCleanup time.Time
	nextVersion uint64
	nextOrder   uint64
	now         func() time.Time
}

type agentMemoryKey struct {
	TenantID  uint64
	UserID    string
	Scope     string
	SessionID string
}

type agentMemoryBucket struct {
	turns   []agentMemoryEntry
	version uint64
}

type agentMemoryEntry struct {
	Question  string
	Titles    []string
	Sources   []agentMemorySource
	ExpiresAt time.Time
	Order     uint64
}

type agentMemorySource struct {
	DocumentID string
	KBID       string
	Revision   int
	Chunks     []agentMemoryChunk
}

type agentMemoryChunk struct {
	ID       string
	Revision int
}

type agentMemoryReference struct {
	Question string   `json:"question"`
	Titles   []string `json:"titles"`
}

func (m *agentMemory) remember(actor Actor, scope, sessionID string, answer Answer) {
	key, valid := agentMemoryKeyFor(actor, scope, sessionID)
	if !valid || !agentMemoryAnswerComplete(answer) {
		return
	}
	entry, valid := agentMemoryBuildEntry(answer)
	if !valid {
		return
	}
	now := m.clockNow()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[agentMemoryKey]*agentMemoryBucket)
	}
	m.cleanupLocked(now)
	m.clearActorSessionLocked(key.TenantID, key.UserID, key.SessionID, key.Scope)
	m.pruneSessionLocked(key, now)

	entry.ExpiresAt = now.Add(agentMemoryTTL)
	entry.Order = m.nextOrderLocked()
	bucket := m.entries[key]
	if bucket == nil {
		bucket = &agentMemoryBucket{}
		m.entries[key] = bucket
	}
	keep := agentMemoryMaxTurns - 1
	turns := make([]agentMemoryEntry, 0, min(len(bucket.turns)+1, agentMemoryMaxTurns))
	if len(bucket.turns) > keep {
		turns = append(turns, bucket.turns[len(bucket.turns)-keep:]...)
	} else {
		turns = append(turns, bucket.turns...)
	}
	bucket.turns = append(turns, entry)
	m.bumpLocked(bucket)
	m.enforceCapacityLocked()
}

func (m *agentMemory) history(ctx context.Context, s *Service, actor Actor, scope, sessionID string) string {
	key, valid := agentMemoryKeyFor(actor, scope, sessionID)
	if !valid {
		return ""
	}
	for range 4 {
		_, entries, version := m.snapshotForHistory(actor, scope, sessionID, m.clockNow())
		if len(entries) == 0 {
			return ""
		}
		if s == nil || s.db == nil || s.now == nil || ctx == nil || ctx.Err() != nil {
			m.clearKey(key)
			return ""
		}
		docIDs, chunkIDs := agentMemorySourceIDs(entries)
		libraries, err := s.searchLibraries(ctx, actor, scope)
		if err != nil {
			m.clearKey(key)
			return ""
		}
		docs, chunks, err := s.currentSources(ctx, docIDs, chunkIDs)
		if err != nil {
			m.clearKey(key)
			return ""
		}
		if !agentMemorySourcesValid(entries, libraries, docs, chunks) {
			m.clearKey(key)
			return ""
		}

		now := m.clockNow()
		m.mu.Lock()
		if m.entries == nil {
			m.mu.Unlock()
			return ""
		}
		m.cleanupLocked(now)
		m.pruneSessionLocked(key, now)
		bucket := m.entries[key]
		if bucket == nil {
			m.mu.Unlock()
			return ""
		}
		if bucket.version != version {
			m.mu.Unlock()
			continue
		}
		result := agentMemoryReferencesJSON(entries)
		m.mu.Unlock()
		return result
	}
	return ""
}

func (m *agentMemory) clockNow() time.Time {
	if m.now != nil {
		return m.now().UTC()
	}
	return time.Now().UTC()
}

func (m *agentMemory) nextOrderLocked() uint64 {
	m.nextOrder++
	return m.nextOrder
}

func (m *agentMemory) bumpLocked(bucket *agentMemoryBucket) {
	m.nextVersion++
	bucket.version = m.nextVersion
}

func (m *agentMemory) cleanupLocked(now time.Time) {
	due := m.nextCleanup.IsZero() || !now.Before(m.nextCleanup) ||
		now.Add(agentMemoryCleanupInterval).Before(m.nextCleanup)
	if !due {
		return
	}
	for key, bucket := range m.entries {
		kept := make([]agentMemoryEntry, 0, len(bucket.turns))
		for _, entry := range bucket.turns {
			if now.Before(entry.ExpiresAt) {
				kept = append(kept, entry)
			}
		}
		if len(kept) == len(bucket.turns) {
			continue
		}
		if len(kept) == 0 {
			delete(m.entries, key)
			continue
		}
		bucket.turns = kept
		m.bumpLocked(bucket)
	}
	m.nextCleanup = now.Add(agentMemoryCleanupInterval)
}

func (m *agentMemory) pruneSessionLocked(key agentMemoryKey, now time.Time) {
	bucket := m.entries[key]
	if bucket == nil {
		return
	}
	kept := make([]agentMemoryEntry, 0, len(bucket.turns))
	for _, entry := range bucket.turns {
		if now.Before(entry.ExpiresAt) {
			kept = append(kept, entry)
		}
	}
	if len(kept) == len(bucket.turns) {
		return
	}
	if len(kept) == 0 {
		delete(m.entries, key)
		return
	}
	bucket.turns = kept
	m.bumpLocked(bucket)
}

func (m *agentMemory) clearActorSessionLocked(tenantID uint64, userID, sessionID, keepScope string) {
	for key := range m.entries {
		if key.TenantID == tenantID && key.UserID == userID &&
			key.SessionID == sessionID && key.Scope != keepScope {
			delete(m.entries, key)
		}
	}
}

func (m *agentMemory) clearKey(key agentMemoryKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, key)
}

func (m *agentMemory) snapshotForHistory(
	actor Actor,
	scope string,
	sessionID string,
	now time.Time,
) (agentMemoryKey, []agentMemoryEntry, uint64) {
	key, _ := agentMemoryKeyFor(actor, scope, sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		return key, nil, 0
	}
	m.cleanupLocked(now)
	m.clearActorSessionLocked(key.TenantID, key.UserID, key.SessionID, key.Scope)
	m.pruneSessionLocked(key, now)
	bucket := m.entries[key]
	if bucket == nil || len(bucket.turns) == 0 {
		return key, nil, 0
	}
	entries := make([]agentMemoryEntry, len(bucket.turns))
	for index, entry := range bucket.turns {
		entries[index] = agentMemoryCopyEntry(entry)
	}
	return key, entries, bucket.version
}

func (m *agentMemory) enforceCapacityLocked() {
	count := 0
	for _, bucket := range m.entries {
		count += len(bucket.turns)
	}
	for count > agentMemoryMaxEntries {
		var oldestKey agentMemoryKey
		oldestIndex := -1
		var oldestOrder uint64
		for key, bucket := range m.entries {
			for index, entry := range bucket.turns {
				if oldestIndex < 0 || entry.Order < oldestOrder {
					oldestKey, oldestIndex, oldestOrder = key, index, entry.Order
				}
			}
		}
		if oldestIndex < 0 {
			return
		}
		bucket := m.entries[oldestKey]
		if len(bucket.turns) == 1 {
			delete(m.entries, oldestKey)
		} else {
			kept := make([]agentMemoryEntry, 0, len(bucket.turns)-1)
			kept = append(kept, bucket.turns[:oldestIndex]...)
			kept = append(kept, bucket.turns[oldestIndex+1:]...)
			bucket.turns = kept
			m.bumpLocked(bucket)
		}
		count--
	}
}

func agentMemoryKeyFor(actor Actor, scope, sessionID string) (agentMemoryKey, bool) {
	if actor.TenantID == 0 || !agentMemoryValidLabel(actor.UserID, 128) ||
		!agentMemoryValidScope(scope) || !agentMemoryValidLabel(sessionID, agentMemoryMaxSessionRunes) {
		return agentMemoryKey{}, false
	}
	return agentMemoryKey{
		TenantID:  actor.TenantID,
		UserID:    actor.UserID,
		Scope:     scope,
		SessionID: sessionID,
	}, true
}

func agentMemoryValidScope(scope string) bool {
	switch scope {
	case "all", SpacePersonal, SpaceDepartment, SpacePlaza:
		return true
	default:
		return false
	}
}

func agentMemoryValidLabel(value string, maxRunes int) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) &&
		utf8.RuneCountInString(value) <= maxRunes && strings.IndexFunc(value, func(char rune) bool {
		return unicode.IsControl(char) || unicode.Is(unicode.Cf, char)
	}) == -1
}

func agentMemoryValidIdentifier(value string) bool {
	return agentMemoryValidLabel(value, 256)
}

func agentMemoryAnswerComplete(answer Answer) bool {
	if answer.Partial {
		return false
	}
	switch answer.Outcome {
	case "answer", "related", "none":
		return true
	default:
		return false
	}
}

func agentMemoryBuildEntry(answer Answer) (agentMemoryEntry, bool) {
	question := agentMemoryCleanText(answer.Question, agentMemoryMaxQuestionRunes)
	if question == "" {
		return agentMemoryEntry{}, false
	}
	sources := make([]agentMemorySource, 0, min(len(answer.Documents), agentMemoryMaxSources))
	byDocument := make(map[string]int, len(sources))
	seenTitles := make(map[string]struct{}, len(sources))
	titles := make([]string, 0, len(sources))
	for _, document := range answer.Documents {
		if len(sources) == agentMemoryMaxSources {
			break
		}
		if !agentMemoryValidIdentifier(document.ID) || document.Revision < 0 ||
			document.KBID != "" && !agentMemoryValidIdentifier(document.KBID) {
			continue
		}
		if index, exists := byDocument[document.ID]; exists {
			if sources[index].KBID != document.KBID || sources[index].Revision != document.Revision {
				return agentMemoryEntry{}, false
			}
			continue
		}
		title := agentMemoryCleanText(document.Title, agentMemoryMaxTitleRunes)
		byDocument[document.ID] = len(sources)
		sources = append(sources, agentMemorySource{
			DocumentID: document.ID,
			KBID:       document.KBID,
			Revision:   document.Revision,
		})
		if title != "" {
			if _, exists := seenTitles[title]; !exists {
				seenTitles[title] = struct{}{}
				titles = append(titles, title)
			}
		}
	}

	type chunkReference struct {
		documentID string
		revision   int
	}
	seenChunks := make(map[string]chunkReference, min(len(answer.Citations), agentMemoryMaxCitations))
	citationCount := 0
	for _, citation := range answer.Citations {
		if citationCount == agentMemoryMaxCitations {
			break
		}
		index, exists := byDocument[citation.DocumentID]
		if !exists || !agentMemoryValidIdentifier(citation.ChunkID) || citation.Revision < 0 {
			continue
		}
		if previous, duplicate := seenChunks[citation.ChunkID]; duplicate {
			if previous.documentID != citation.DocumentID || previous.revision != citation.Revision {
				return agentMemoryEntry{}, false
			}
			continue
		}
		seenChunks[citation.ChunkID] = chunkReference{
			documentID: citation.DocumentID,
			revision:   citation.Revision,
		}
		sources[index].Chunks = append(sources[index].Chunks, agentMemoryChunk{
			ID:       citation.ChunkID,
			Revision: citation.Revision,
		})
		citationCount++
	}

	return agentMemoryEntry{
		Question: question,
		Titles:   titles,
		Sources:  sources,
	}, true
}

func agentMemoryCleanText(value string, limit int) string {
	if limit <= 0 || !utf8.ValidString(value) {
		return ""
	}
	value = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) {
			return ' '
		}
		return char
	}, value)
	value = strings.Join(strings.Fields(value), " ")
	value = maskSensitiveText(value)
	value = agentMemoryHandleText.ReplaceAllString(value, "〔已脱敏〕")
	runes := []rune(value)
	if len(runes) > limit {
		value = strings.TrimSpace(string(runes[:limit]))
	}
	return value
}

func agentMemoryCopyEntry(entry agentMemoryEntry) agentMemoryEntry {
	copied := entry
	copied.Titles = append([]string(nil), entry.Titles...)
	copied.Sources = make([]agentMemorySource, len(entry.Sources))
	for index, source := range entry.Sources {
		copied.Sources[index] = source
		copied.Sources[index].Chunks = append([]agentMemoryChunk(nil), source.Chunks...)
	}
	return copied
}

func agentMemorySourceIDs(entries []agentMemoryEntry) ([]string, []string) {
	docIDs := make([]string, 0, len(entries))
	chunkIDs := make([]string, 0, len(entries))
	seenDocs := make(map[string]struct{}, len(entries))
	seenChunks := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		for _, source := range entry.Sources {
			if _, exists := seenDocs[source.DocumentID]; !exists {
				seenDocs[source.DocumentID] = struct{}{}
				docIDs = append(docIDs, source.DocumentID)
			}
			for _, chunk := range source.Chunks {
				if _, exists := seenChunks[chunk.ID]; !exists {
					seenChunks[chunk.ID] = struct{}{}
					chunkIDs = append(chunkIDs, chunk.ID)
				}
			}
		}
	}
	return docIDs, chunkIDs
}

func agentMemorySourcesValid(
	entries []agentMemoryEntry,
	libraries map[string]searchLibrary,
	docs map[string]types.Knowledge,
	chunks map[string]types.Chunk,
) bool {
	for _, entry := range entries {
		for _, source := range entry.Sources {
			doc, exists := docs[source.DocumentID]
			if !exists || doc.ID != source.DocumentID {
				return false
			}
			libraryID := source.KBID
			if libraryID == "" {
				libraryID = doc.KnowledgeBaseID
			}
			if libraryID == "" || doc.KnowledgeBaseID != libraryID {
				return false
			}
			library, allowed := libraries[libraryID]
			if !allowed || library.ID != libraryID || !library.Level.AtLeast(LevelRead) {
				return false
			}
			if doc.TenantID == 0 || doc.TenantID != library.TenantID || doc.DocumentRevision != source.Revision {
				return false
			}
			for _, reference := range source.Chunks {
				chunk, exists := chunks[reference.ID]
				if !exists || chunk.ID != reference.ID || chunk.KnowledgeID != doc.ID ||
					chunk.KnowledgeBaseID != doc.KnowledgeBaseID || chunk.TenantID != doc.TenantID ||
					chunk.ContentRevision != reference.Revision {
					return false
				}
			}
		}
	}
	return true
}

func agentMemoryReferencesJSON(entries []agentMemoryEntry) string {
	references := make([]agentMemoryReference, 0, len(entries))
	for _, entry := range entries {
		references = append(references, agentMemoryReference{
			Question: entry.Question,
			Titles:   append([]string{}, entry.Titles...),
		})
	}
	raw, err := json.Marshal(references)
	if err != nil {
		return ""
	}
	return string(raw)
}
