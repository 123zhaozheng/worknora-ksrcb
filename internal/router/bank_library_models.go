package router

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type libraryModelPreparer struct {
	base   bankspace.NativeKBPreparer
	models interfaces.ModelService
}

func withLibraryModels(base bankspace.NativeKBPreparer, models interfaces.ModelService) bankspace.NativeKBPreparer {
	if base == nil || models == nil {
		return base
	}
	return libraryModelPreparer{base: base, models: models}
}

func (p libraryModelPreparer) PrepareKnowledgeBase(ctx context.Context, kb *types.KnowledgeBase) error {
	if kb.EmbeddingModelID == "" || kb.SummaryModelID == "" {
		list, err := p.models.ListModels(ctx)
		if err != nil {
			return fmt.Errorf("模型列表加载失败，请稍后重试")
		}
		if kb.EmbeddingModelID == "" {
			kb.EmbeddingModelID, err = libraryModelID(list, types.ModelTypeEmbedding, "向量")
			if err != nil {
				return err
			}
		}
		if kb.SummaryModelID == "" {
			kb.SummaryModelID, err = libraryModelID(list, types.ModelTypeKnowledgeQA, "文本")
			if err != nil {
				return err
			}
		}
	}
	return p.base.PrepareKnowledgeBase(ctx, kb)
}

func libraryModelID(list []*types.Model, kind types.ModelType, label string) (string, error) {
	slot := bankspace.LibraryModel(list, kind)
	if slot.ID == "" {
		return "", fmt.Errorf("%s模型%s", label, slot.Error)
	}
	return slot.ID, nil
}
