package bankread

import (
	"context"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type publicationLookup interface {
	active(context.Context, Scope) (map[string]activeVersion, error)
	activeOne(context.Context, Scope, string) (activeVersion, bool, error)
}

type nativeStore struct {
	db          *gorm.DB
	publication publicationLookup
	channel     string
}

func nativeStoreFor(db *gorm.DB, projection publicationLookup, channel string) nativeStore {
	if db != nil {
		// Do not interpolate an employee's question into DB diagnostics.
		db = db.Session(&gorm.Session{Logger: db.Logger.LogMode(logger.Silent)})
	}
	return nativeStore{db, projection, channel}
}

func (s nativeStore) active(ctx context.Context, scope Scope) (map[string]activeVersion, error) {
	if s.publication == nil {
		return nil, ErrUnavailable
	}
	return s.publication.active(ctx, scope)
}

func (s nativeStore) activeOne(ctx context.Context, scope Scope, id string) (activeVersion, bool, error) {
	if s.publication == nil {
		return activeVersion{}, false, ErrUnavailable
	}
	return s.publication.activeOne(ctx, scope, id)
}

const idsPerSQL = 128

// Every source query verifies enable/parse state, scope provenance and the
// expected native bank-managed type. Candidate IDs come only from Reader's
// active-publication and policy intersection; no direct provider call exists.
func (s nativeStore) docs(ctx context.Context, scope Scope) *gorm.DB {
	return s.db.WithContext(ctx).Table("knowledges AS k").
		Where("k.tenant_id=? AND k.knowledge_base_id=?", scope.TenantID, scope.LibraryID).
		Where("k.deleted_at IS NULL AND k.parse_status=? AND k.enable_status=?", "completed", "enabled").
		Where("k.type=? AND k.source=? AND k.channel=?", "manual", "manual", s.channel)
}

const joinCoordinates = "c.knowledge_id=k.id AND c.tenant_id=k.tenant_id AND c.knowledge_base_id=k.knowledge_base_id"
const readyChunkSQL = "c.deleted_at IS NULL AND c.is_enabled=? AND c.index_status=? AND c.chunk_type=?"
const docProjection = "k.tenant_id, k.knowledge_base_id AS library_id, k.id AS document_id, k.title AS document_title"
const bodyProjection = docProjection + ", c.id AS chunk_id, c.content_revision AS chunk_version, c.chunk_index, c.content"

func (s nativeStore) chunks(ctx context.Context, scope Scope) *gorm.DB {
	return s.docs(ctx, scope).Joins("JOIN chunks c ON "+joinCoordinates).
		Where(readyChunkSQL, true, "ready", "text").Select(bodyProjection)
}

func validSQLScope(scope Scope) bool {
	return scope.NativeAllowed && scope.TenantID > 0 && validID(scope.LibraryID, 36)
}

func (s nativeStore) list(ctx context.Context, scope Scope, ids []string, limit int) ([]metaRow, error) {
	if s.db == nil || s.channel == "" || !validSQLScope(scope) || limit < 1 || limit > maxList || len(ids) > maxWindow {
		return nil, ErrUnavailable
	}
	out := make([]metaRow, 0)
	for i := 0; i < len(ids) && len(out) < limit; i += idsPerSQL {
		picked := ids[i:min(i+idsPerSQL, len(ids))]
		var group []metaRow
		tx := s.docs(ctx, scope).Select(docProjection).Where("k.id IN ?", picked).
			Where("EXISTS (SELECT 1 FROM chunks c WHERE "+joinCoordinates+" AND "+readyChunkSQL+")",
				true, "ready", "text").
			Order("k.id").Limit(limit - len(out)).Scan(&group)
		if tx.Error != nil {
			return nil, ErrUnavailable
		}
		out = append(out, group...)
	}
	return out, nil
}

type chunkProjection struct {
	TenantID                             uint64
	LibraryID, DocumentID, DocumentTitle string
	ChunkID, Content                     string
	ChunkVersion, ChunkIndex             int
}

func readProjection(q *gorm.DB) ([]bodyRow, error) {
	var raw []chunkProjection
	if err := q.Scan(&raw).Error; err != nil {
		return nil, ErrUnavailable
	}
	out := make([]bodyRow, 0, len(raw))
	for _, v := range raw {
		out = append(out, bodyRow{
			metaRow: metaRow{v.TenantID, v.LibraryID, v.DocumentID, v.DocumentTitle},
			ChunkID: v.ChunkID, Content: v.Content, ChunkVersion: v.ChunkVersion, ChunkIndex: v.ChunkIndex,
		})
	}
	return out, nil
}

func (s nativeStore) find(ctx context.Context, scope Scope, ids []string, term string, limit int) ([]bodyRow, error) {
	if s.db == nil || s.channel == "" || !validSQLScope(scope) || len(ids) > maxWindow || term == "" || limit < 1 || limit > maxHits {
		return nil, ErrUnavailable
	}
	out := make([]bodyRow, 0)
	like := "%" + strings.NewReplacer("!", "!!", "_", "!_", "%", "!%").Replace(strings.ToLower(term)) + "%"
	for i := 0; i < len(ids) && len(out) < limit; i += idsPerSQL {
		picked := ids[i:min(i+idsPerSQL, len(ids))]
		rows, err := readProjection(s.chunks(ctx, scope).Where("k.id IN ?", picked).Where("LOWER(c.content) LIKE ? ESCAPE '!'", like).
			Order("k.id,c.chunk_index,c.id").Limit(limit - len(out)))
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func (s nativeStore) view(ctx context.Context, scope Scope, doc, chunk string, offset, limit int) ([]bodyRow, error) {
	if s.db == nil || s.channel == "" || !validSQLScope(scope) || !validID(doc, 36) || chunk != "" && !validID(chunk, 36) ||
		offset < 0 || offset >= maxPage || limit < 1 || limit > 2 {
		return nil, ErrUnavailable
	}
	q := s.chunks(ctx, scope).Where("k.id=?", doc)
	if chunk != "" {
		q = q.Where("c.id=?", chunk)
	}
	return readProjection(q.Order("c.chunk_index,c.id").Offset(offset).Limit(limit))
}
