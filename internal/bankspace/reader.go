package bankspace

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

func (lookup *shareLookup) LimitReaderFields(ctx context.Context, docs []*types.Knowledge) error {
	actor, ok := WebActor(ctx)
	if !ok {
		return scopeUnavailable()
	}
	scope := retrievalScope{lookup: lookup, actor: actor, ctx: ctx, owners: make(map[string]uint64)}
	for _, doc := range docs {
		if doc != nil && doc.TenantID != actor.TenantID {
			scope.owners[doc.KnowledgeBaseID] = doc.TenantID
		}
	}
	if len(scope.owners) == 0 {
		return nil
	}
	levels, err := scope.levels()
	if err != nil {
		return err
	}
	for index, doc := range docs {
		if doc == nil || doc.TenantID == actor.TenantID {
			continue
		}
		if scope.owners[doc.KnowledgeBaseID] != doc.TenantID || levels[doc.KnowledgeBaseID] == LevelNone {
			return scopeUnavailable()
		}
		if levels[doc.KnowledgeBaseID] == LevelSearchOnly {
			docs[index] = &types.Knowledge{
				ID: doc.ID, KnowledgeBaseID: doc.KnowledgeBaseID, KnowledgeBaseName: doc.KnowledgeBaseName,
				Type: doc.Type, Title: excerptText(doc.Title, 200), FileName: excerptText(doc.FileName, 200),
				FileType: doc.FileType, UpdatedAt: doc.UpdatedAt, CreatedAt: doc.CreatedAt, ParseStatus: doc.ParseStatus,
			}
		}
	}
	return nil
}
