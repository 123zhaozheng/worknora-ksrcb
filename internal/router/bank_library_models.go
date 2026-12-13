package router

import (
	"context"
	"fmt"
	"slices"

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
	var workspace, defaults, shared []*types.Model
	for _, model := range list {
		if model == nil || model.Type != kind {
			continue
		}
		switch {
		case slices.Contains(model.DefaultFor, string(kind)):
			workspace = append(workspace, model)
		case model.IsBuiltin && model.IsDefault:
			defaults = append(defaults, model)
		case model.IsBuiltin && model.Status == types.ModelStatusActive:
			shared = append(shared, model)
		}
	}
	for _, candidates := range [][]*types.Model{workspace, defaults, shared} {
		if len(candidates) > 1 {
			return "", fmt.Errorf("%s模型选择冲突，请联系平台管理员指定唯一默认项", label)
		}
		if len(candidates) == 1 {
			if selected := types.PickDefaultModel(candidates, kind); selected != nil && selected.ID != "" {
				return selected.ID, nil
			}
			break
		}
	}
	return "", fmt.Errorf("默认%s模型不可用，请联系平台管理员检查全行模型配置", label)
}
