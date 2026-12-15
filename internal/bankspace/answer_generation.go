package bankspace

import (
	"context"
	"maps"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/models"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

const answerGenerationMaxTokens = 512

func (s *Service) answerGenerationModel(ctx context.Context) (*types.Model, error) {
	defaults, err := mcEffectiveDefaults(ctx, s.db.WithContext(ctx))
	id := strings.TrimSpace(defaults.Text)
	if err != nil || id == "" {
		return nil, err
	}
	model, err := s.models.GetModelByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if model == nil || model.ID != id || model.Type != types.ModelTypeKnowledgeQA ||
		!model.IsBuiltin || model.Status != types.ModelStatusActive {
		return nil, nil
	}
	return model, nil
}

// The generic OpenAI adapter uses chat_template_kwargs. The bank's DeepSeek
// gateway expects thinking.type and counts reasoning against the output cap.
// Respect explicit provider overrides and scope this adjustment to QA.
func answerChatConfig(model *types.Model) (*chat.ChatConfig, bool) {
	config := chat.ConfigFromModel(model, "", "")
	if model.Parameters.Provider != "generic" || !strings.HasPrefix(strings.ToLower(model.Name), "deepseek-v4") ||
		config.ExtraConfig[models.ExtraThinkingControl] != "" || config.Spec != nil {
		return config, false
	}
	extra := make(map[string]string, len(config.ExtraConfig)+1)
	maps.Copy(extra, config.ExtraConfig)
	extra[models.ExtraThinkingControl] = "thinking_type"
	config.ExtraConfig = extra
	return config, true
}

func (s *Service) answerChat(ctx context.Context, model *types.Model) (chat.Chat, error) {
	config, specialized := answerChatConfig(model)
	if specialized {
		return chat.NewRemoteChat(config)
	}
	return s.models.GetChatModel(ctx, model.ID)
}

func answerGenerationOptions(model *types.Model, profile *modelProfile) *chat.ChatOptions {
	options := &chat.ChatOptions{MaxTokens: answerGenerationMaxTokens, ReasoningEffort: api.ReasoningOff}
	if limit := model.Parameters.MaxOutputTokens; limit > 0 && limit < options.MaxTokens {
		options.MaxTokens = limit
	}
	if profile != nil {
		if profile.Temperature != nil {
			options.Temperature = restoreProfileFloat(*profile.Temperature)
			options.TemperatureSet = true
		}
		if profile.TopP != nil {
			options.TopP = restoreProfileFloat(*profile.TopP)
		}
	}
	return options
}

// PostgreSQL REAL returns float32 noise; recover its shortest round-trip
// decimal while leaving float64 values untouched.
func restoreProfileFloat(value float64) float64 {
	if float64(float32(value)) != value {
		return value
	}
	if restored, err := strconv.ParseFloat(strconv.FormatFloat(value, 'g', -1, 32), 64); err == nil {
		return restored
	}
	return value
}
