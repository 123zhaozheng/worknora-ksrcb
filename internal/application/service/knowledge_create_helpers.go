package service

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// errInvalidJSONContent marks a synchronous JSON validation rejection during
// datasource replacement so sync treats it as a permanent per-item rejection
// without changing the HTTP upload API's error code.
var errInvalidJSONContent = errors.New("invalid JSON content")

// knowledgeReplacement is local to a single creation pipeline; a successful
// persist switches the live rows before that pipeline can enqueue a worker.
type knowledgeReplacement struct {
	previous  *types.Knowledge
	metadata  map[string]string
	tagIDs    []string
	committed bool
	keepFile  bool // a failed commit/read may still have published the new path
}

func (s *knowledgeService) checkKnowledgeForCreation(ctx context.Context, tenantID uint64, kbID string,
	replacement *knowledgeReplacement, params *types.KnowledgeCheckParams,
) (bool, *types.Knowledge, error) {
	if replacement != nil {
		params.ExcludeKnowledgeID = replacement.previous.ID
	}
	return s.repo.CheckKnowledgeExists(ctx, tenantID, kbID, params)
}

func (s *knowledgeService) persistKnowledgeForCreation(ctx context.Context, knowledge *types.Knowledge,
	replacement *knowledgeReplacement,
) error {
	if replacement == nil {
		return s.repo.CreateKnowledge(ctx, knowledge)
	}
	// URL creation normally has no datasource metadata. Include it in the same
	// INSERT so a committed replacement is immediately discoverable on retry.
	metadata, err := mergeKnowledgeMetadata(knowledge.Metadata, replacement.metadata)
	if err != nil {
		return err
	}
	knowledge.Metadata = metadata
	if err := s.repo.ReplaceKnowledge(ctx, replacement.previous, knowledge, replacement.tagIDs); err != nil {
		// A commit can succeed while its acknowledgement is lost. Only discard
		// the staged file when a read confirms the previous row is still live.
		cleanupCtx := context.WithoutCancel(ctx)
		old, oldErr := s.repo.GetKnowledgeByID(cleanupCtx, replacement.previous.TenantID, replacement.previous.ID)
		if oldErr == nil && old != nil {
			return err
		}
		current, readErr := s.repo.GetKnowledgeByID(cleanupCtx, knowledge.TenantID, knowledge.ID)
		if readErr != nil || current == nil {
			replacement.keepFile = true
			return err
		}
		logger.Warnf(ctx, "Knowledge replacement %s committed despite reported error: %v", knowledge.ID, err)
	}
	replacement.committed = true
	return nil
}

// Replacement tags were inserted with the row transaction. Normal uploads keep
// their existing validation/persistence behavior.
func (s *knowledgeService) attachCreationTags(ctx context.Context, knowledge *types.Knowledge,
	tagIDs []string, replacement *knowledgeReplacement,
) error {
	if replacement == nil {
		return s.setAndAttachKnowledgeTags(ctx, knowledge.TenantID, knowledge.KnowledgeBaseID, knowledge, tagIDs)
	}
	s.attachTagsToKnowledge(ctx, knowledge)
	return nil
}

// Retirement used to free this storage before creation checked quota. Preserve
// that allowance without changing the shared tenant snapshot before commit.
func knowledgeCreationStorageUsed(tenant *types.Tenant, replacement *knowledgeReplacement) int64 {
	used := tenant.StorageUsed
	if replacement != nil {
		used -= replacement.previous.StorageSize
	}
	return used
}
