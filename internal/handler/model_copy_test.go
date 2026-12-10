package handler

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type stubCopyModelService struct {
	interfaces.ModelService
	sourceID    string
	displayName string
	model       *types.Model
}

func (s *stubCopyModelService) CopyModel(_ context.Context, sourceID, displayName string) (*types.Model, error) {
	s.sourceID = sourceID
	s.displayName = displayName
	return s.model, nil
}
