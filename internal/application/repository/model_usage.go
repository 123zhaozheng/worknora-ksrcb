package repository

import (
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func knowledgeBaseModelUsageBindings(kb *types.KnowledgeBase, modelID string) []types.ModelUsageBinding {
	bindings := make([]types.ModelUsageBinding, 0, 8)
	if kb.EmbeddingModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingEmbeddingModel)
	}
	if kb.SummaryModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingSummaryModel)
	}
	if kb.QuestionGenerationConfig != nil && kb.QuestionGenerationConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingQuestionModel)
	}
	if kb.ImageProcessingConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingImageProcessingModel)
	}
	if kb.VLMConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingVLMModel)
	}
	if kb.ASRConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingASRModel)
	}
	if kb.WikiConfig != nil && kb.WikiConfig.SynthesisModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingWikiSynthesisModel)
	}
	if kb.AutoTagConfig != nil && kb.AutoTagConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingAutoTagModel)
	}
	return bindings
}

// scopeKnowledgeBasesByModelID filters knowledge_bases rows that reference
// modelID in any model-binding field.
func scopeKnowledgeBasesByModelID(db *gorm.DB, modelID string) *gorm.DB {
	if db.Dialector.Name() == "postgres" {
		return db.Where(
			"embedding_model_id = ? OR summary_model_id = ? OR "+
				"image_processing_config->>'model_id' = ? OR "+
				"vlm_config->>'model_id' = ? OR "+
				"asr_config->>'model_id' = ? OR "+
				"wiki_config->>'synthesis_model_id' = ? OR "+
				"auto_tag_config->>'model_id' = ? OR "+
				"question_generation_config->>'model_id' = ?",
			modelID, modelID, modelID, modelID, modelID, modelID, modelID, modelID,
		)
	}
	return db.Where(
		"embedding_model_id = ? OR summary_model_id = ? OR "+
			"json_extract(image_processing_config, '$.model_id') = ? OR "+
			"json_extract(vlm_config, '$.model_id') = ? OR "+
			"json_extract(asr_config, '$.model_id') = ? OR "+
			"json_extract(wiki_config, '$.synthesis_model_id') = ? OR "+
			"json_extract(auto_tag_config, '$.model_id') = ? OR "+
			"json_extract(question_generation_config, '$.model_id') = ?",
		modelID, modelID, modelID, modelID, modelID, modelID, modelID, modelID,
	)
}

// AnyKnowledgeBaseUsesModel checks all tenants, including temporary libraries,
// inside a bank-admin retirement transaction. Return no names or contents:
// reference checks are not permission to inspect another tenant's library.
func AnyKnowledgeBaseUsesModel(tx *gorm.DB, modelID string) (bool, error) {
	query := scopeKnowledgeBasesByModelID(tx.Model(&types.KnowledgeBase{}), modelID)
	var ids []string
	err := query.Limit(1).Pluck("id", &ids).Error
	return len(ids) != 0, err
}
