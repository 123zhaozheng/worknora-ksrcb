package repository

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestDocumentVisibilityInSearchAndParserUpdates(t *testing.T) {
	db := setupKnowledgeTestDB(t)
	require.NoError(t, db.Exec("ALTER TABLE knowledges ADD COLUMN custom_metadata TEXT").Error)
	ctx := context.Background()
	require.NoError(t, db.Exec("CREATE TABLE knowledge_bases(id TEXT PRIMARY KEY, name TEXT,tenant_id INTEGER,type TEXT); INSERT INTO knowledge_bases VALUES ('k','制度',7,'document');").Error)
	repo := NewKnowledgeRepository(db)
	for _, state := range []string{"", types.DocPending, types.DocReview, types.DocApproved, types.DocWithdrawn, types.DocSuggested} {
		k := &types.Knowledge{ID: "id" + state, TenantID: 7, KnowledgeBaseID: "k", Type: "file", Title: "贷款", ParseStatus: "completed"}
		k.DocumentState = state
		require.NoError(t, repo.CreateKnowledge(ctx, k))
	}
	stale, err := repo.GetKnowledgeByID(ctx, 7, "idapproved")
	require.NoError(t, err)
	require.NoError(t, repo.UpdateKnowledgeColumn(ctx, stale.ID, "document_suggestion", "{}"))
	require.NoError(t, db.Exec("UPDATE knowledges SET valid_through='2000-01-01',document_revision=4 WHERE id=?", stale.ID).Error)
	require.NoError(t, repo.UpdateKnowledge(ctx, stale))
	fresh, err := repo.GetKnowledgeByID(ctx, 7, stale.ID)
	require.NoError(t, err)
	require.Equal(t, "{}", fresh.DocumentSuggestion)
	require.Equal(t, 4, fresh.DocumentRevision)
	got, more, total, err := repo.SearchKnowledgeInScopes(ctx, []types.KnowledgeSearchScope{{TenantID: 7, KBID: "k"}}, "贷款", 0, 10, nil)
	require.NoError(t, err)
	require.False(t, more)
	require.EqualValues(t, 2, total)
	require.Len(t, got, 2)
	require.ElementsMatch(t, []string{"id", "idsuggested"}, []string{got[0].ID, got[1].ID})
}

func TestGalleryOnlyUsesCurrentDocuments(t *testing.T) {
	db := setupChunkTestDB(t)
	applyChunkImagesMigration(t, db)
	require.NoError(t, db.Exec(knowledgesTestDDL).Error)
	fx := newImageFixture(t, db)
	shared := `[{"url":"https://example.com/logo.png","caption":"logo"}]`
	old := fx.addRaw("text", 0, shared)
	hidden := fx.addRaw("text", 1, shared)
	require.NoError(t, db.Model(hidden).Update("knowledge_id", "newer").Error)
	require.NoError(t, db.Exec("INSERT INTO knowledges(id,tenant_id,knowledge_base_id,document_state) VALUES (?,1,?,''), ('newer',1,?,'pending')", old.KnowledgeID, fx.kbID, fx.kbID).Error)
	for _, ids := range [][]string{nil, {old.KnowledgeID, "newer"}} {
		rows, total := fx.list(types.ImageAssetQuery{CurrentOnly: true, KnowledgeIDs: ids})
		require.EqualValues(t, 1, total)
		require.Len(t, rows, 1)
		require.Equal(t, old.ID, rows[0].ChunkID)
	}
}
