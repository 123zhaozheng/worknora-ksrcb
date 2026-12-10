package router

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// errNoLibraryEmbedding is returned when a department library would be created
// without any embedding model the workspace can use: approved drafts in it
// could never be indexed, so creation is refused instead.
var errNoLibraryEmbedding = errors.New("no embedding model available for department library")

// libraryModelPreparer gives a department library the embedding model its
// workspace would use by default. Department administrators create these
// libraries without seeing model settings, so the choice cannot be left to them.
type libraryModelPreparer struct {
	base   bankaccess.NativeKBPreparer
	models interfaces.ModelService
}

func withLibraryEmbedding(base bankaccess.NativeKBPreparer, models interfaces.ModelService) bankaccess.NativeKBPreparer {
	if base == nil || models == nil {
		return base
	}
	return libraryModelPreparer{base: base, models: models}
}

func (p libraryModelPreparer) PrepareKnowledgeBase(ctx context.Context, kb *types.KnowledgeBase) error {
	if kb.EmbeddingModelID == "" {
		list, err := p.models.ListModels(ctx)
		if err != nil {
			return err
		}
		id := defaultEmbeddingModel(list)
		if id == "" {
			return errNoLibraryEmbedding
		}
		kb.EmbeddingModelID = id
	}
	return p.base.PrepareKnowledgeBase(ctx, kb)
}

// defaultEmbeddingModel prefers the workspace default, then a model shared by
// the system administrator, then any other usable embedding model.
func defaultEmbeddingModel(list []*types.Model) string {
	best, rank := "", 0
	for _, m := range list {
		if m == nil || m.Type != types.ModelTypeEmbedding || m.ID == "" ||
			(m.Status != "" && m.Status != types.ModelStatusActive) {
			continue
		}
		r := 1
		switch {
		case m.IsDefault:
			r = 3
		case m.IsBuiltin:
			r = 2
		}
		if r > rank {
			best, rank = m.ID, r
		}
	}
	return best
}
