package bankspace

import (
	"context"
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/types"
)

func (lookup *shareLookup) LimitReaderFields(ctx context.Context, docs []*types.Knowledge) error {
	actor, web := WebActor(ctx)
	if !web && types.PrincipalAuthSourceFromContext(ctx) == types.AuthSourceWeb {
		return scopeUnavailable()
	}
	scope := retrievalScope{lookup: lookup, actor: actor, ctx: ctx, owners: make(map[string]uint64)}
	var ids, docIDs []string
	for _, doc := range docs {
		if doc == nil {
			continue
		}
		ids = append(ids, doc.KnowledgeBaseID)
		docIDs = append(docIDs, doc.ID)
		if web && doc.TenantID != actor.TenantID {
			scope.owners[doc.KnowledgeBaseID] = doc.TenantID
		}
	}
	configs, err := governanceFor(lookup.space.db.WithContext(ctx), ids)
	if err != nil {
		return scopeUnavailable()
	}
	var levels map[string]Level
	if len(scope.owners) > 0 {
		levels, err = scope.levels()
		if err != nil {
			return err
		}
	}
	var excerpts map[string]bool
	if len(scope.owners) > 0 {
		excerpts, err = viewerPlazaFilter(lookup.space.db.WithContext(ctx), actor, ids).excerpts(docIDs)
		if err != nil {
			return scopeUnavailable()
		}
	}
	for index, doc := range docs {
		if doc == nil || web && doc.TenantID == actor.TenantID {
			continue
		}
		level := levels[doc.KnowledgeBaseID]
		if web && (scope.owners[doc.KnowledgeBaseID] != doc.TenantID || level == LevelNone) {
			return scopeUnavailable()
		}
		if level == LevelSearchOnly || excerpts[doc.ID] {
			docs[index] = &types.Knowledge{
				ID: doc.ID, KnowledgeBaseID: doc.KnowledgeBaseID, KnowledgeBaseName: doc.KnowledgeBaseName,
				Type: doc.Type, Title: excerptText(doc.Title, 200), FileName: excerptText(doc.FileName, 200),
				FileType: doc.FileType, UpdatedAt: doc.UpdatedAt, CreatedAt: doc.CreatedAt, ParseStatus: doc.ParseStatus,
			}
			continue
		}
		config := configs[doc.KnowledgeBaseID]
		if config.blocksDownload(level) || config.Review && !level.AtLeast(LevelEdit) {
			view := *doc
			if config.blocksDownload(level) {
				view.FilePath, view.Source, view.FileHash = "", "", ""
				if !level.AtLeast(LevelEdit) || doc.Type != types.KnowledgeTypeManual {
					view.Metadata = nil
				}
			}
			if config.Review && !level.AtLeast(LevelEdit) {
				var fields map[string]json.RawMessage
				if json.Unmarshal(view.CustomMetadata, &fields) == nil {
					delete(fields, "responsible_person")
					delete(fields, "责任人")
					view.CustomMetadata, err = json.Marshal(fields)
					if err != nil {
						return scopeUnavailable()
					}
				} else {
					view.CustomMetadata = nil
				}
			}
			docs[index] = &view
		}
	}
	return nil
}
