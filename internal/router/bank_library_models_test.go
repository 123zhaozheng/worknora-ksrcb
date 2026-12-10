package router

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type fakeModels struct {
	interfaces.ModelService
	list []*types.Model
}

func (f fakeModels) ListModels(context.Context) ([]*types.Model, error) { return f.list, nil }

type recordingPreparer struct{ got string }

func (r *recordingPreparer) PrepareKnowledgeBase(_ context.Context, kb *types.KnowledgeBase) error {
	r.got = kb.EmbeddingModelID
	return nil
}

func TestDepartmentLibraryGetsDefaultEmbedding(t *testing.T) {
	list := []*types.Model{
		{ID: "chat", Type: types.ModelTypeKnowledgeQA, IsDefault: true},
		{ID: "other", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive},
		{ID: "shared", Type: types.ModelTypeEmbedding, IsBuiltin: true, Status: types.ModelStatusActive},
		{ID: "broken", Type: types.ModelTypeEmbedding, IsDefault: true, Status: "download_failed"},
	}
	rec := &recordingPreparer{}
	if err := withLibraryEmbedding(rec, fakeModels{list: list}).PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{}); err != nil {
		t.Fatal(err)
	}
	if rec.got != "shared" {
		t.Fatalf("embedding = %q, want shared", rec.got)
	}
	list = append(list, &types.Model{ID: "default", Type: types.ModelTypeEmbedding, IsDefault: true})
	_ = withLibraryEmbedding(rec, fakeModels{list: list}).PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{})
	if rec.got != "default" {
		t.Fatalf("embedding = %q, want default", rec.got)
	}
	_ = withLibraryEmbedding(rec, fakeModels{list: list}).PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{EmbeddingModelID: "chosen"})
	if rec.got != "chosen" {
		t.Fatalf("explicit choice overwritten: %q", rec.got)
	}
}

func TestDepartmentLibraryRefusedWithoutEmbedding(t *testing.T) {
	rec := &recordingPreparer{}
	err := withLibraryEmbedding(rec, fakeModels{list: []*types.Model{{ID: "chat", Type: types.ModelTypeKnowledgeQA}}}).
		PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{})
	if err == nil || rec.got != "" {
		t.Fatalf("err=%v got=%q", err, rec.got)
	}
}
