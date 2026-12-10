package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestDelegatedDraftUpdateCannotUndoLaterPublication(t *testing.T) {
	db := setupKnowledgeTestDB(t)
	r := NewKnowledgeRepository(db)
	ctx := context.Background()
	require.NoError(t, db.Exec("INSERT INTO knowledges (id, tenant_id, knowledge_base_id, type, parse_status, title) VALUES ('fixture',1,'retail','manual','draft','before')").Error)
	k := &types.Knowledge{ID: "fixture", TenantID: 1, KnowledgeBaseID: "retail", Title: "edited", UpdatedAt: time.Now()}
	require.NoError(t, r.UpdateUnpublishedManualDraft(ctx, k))
	require.NoError(t, db.Exec("UPDATE knowledges SET parse_status='pending', title='reviewed' WHERE id='fixture'").Error)
	require.Error(t, r.UpdateUnpublishedManualDraft(ctx, k))
	var title string
	require.NoError(t, db.Raw("SELECT title FROM knowledges WHERE id='fixture'").Scan(&title).Error)
	require.Equal(t, "reviewed", title)
	require.NoError(t, db.Exec("DELETE FROM knowledges WHERE id='fixture'").Error)
	require.Error(t, r.UpdateUnpublishedManualDraft(ctx, k))
}
