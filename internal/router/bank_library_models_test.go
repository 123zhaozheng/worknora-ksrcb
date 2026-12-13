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

type recordingPreparer struct{ got, summary string }

func (r *recordingPreparer) PrepareKnowledgeBase(_ context.Context, kb *types.KnowledgeBase) error {
	r.got = kb.EmbeddingModelID
	r.summary = kb.SummaryModelID
	return nil
}

func TestDepartmentLibraryGetsDefaultEmbedding(t *testing.T) {
	list := []*types.Model{
		{ID: "chat", Type: types.ModelTypeKnowledgeQA, IsBuiltin: true, IsDefault: true, Status: types.ModelStatusActive},
		{ID: "other", Type: types.ModelTypeEmbedding, IsDefault: true, Status: types.ModelStatusActive},
		{ID: "shared", Type: types.ModelTypeEmbedding, IsBuiltin: true, Status: types.ModelStatusActive},
		{ID: "broken", Type: types.ModelTypeEmbedding, IsDefault: true, Status: "download_failed"},
	}
	rec := &recordingPreparer{}
	if err := withLibraryModels(rec, fakeModels{list: list}).PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{}); err != nil {
		t.Fatal(err)
	}
	if rec.got != "shared" || rec.summary != "chat" {
		t.Fatalf("unexpected bindings %+v", rec)
	}
	list = append(list, &types.Model{ID: "default", Type: types.ModelTypeEmbedding, DefaultFor: []string{"Embedding"}, Status: types.ModelStatusActive})
	_ = withLibraryModels(rec, fakeModels{list: list}).PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{})
	if rec.got != "default" {
		t.Fatalf("embedding = %q, want default", rec.got)
	}
	_ = withLibraryModels(rec, fakeModels{}).PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{EmbeddingModelID: "chosen", SummaryModelID: "chosen-chat"})
	if rec.got != "chosen" || rec.summary != "chosen-chat" {
		t.Fatalf("explicit choice overwritten: %+v", rec)
	}
}

func TestDepartmentLibraryRefusedWithoutEmbedding(t *testing.T) {
	rec := &recordingPreparer{}
	err := withLibraryModels(rec, fakeModels{list: []*types.Model{{ID: "chat", Type: types.ModelTypeKnowledgeQA}}}).
		PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{})
	if err == nil || rec.got != "" {
		t.Fatalf("err=%v got=%q", err, rec.got)
	}
}

func TestDepartmentLibraryRequiresUsableSummary(t *testing.T) {
	chat := &types.Model{ID: "a", Type: types.ModelTypeKnowledgeQA, IsBuiltin: true, IsDefault: true, Status: types.ModelStatusActive}
	for _, list := range [][]*types.Model{
		nil,
		{chat, {ID: "b", Type: chat.Type, IsBuiltin: true, IsDefault: true, Status: types.ModelStatusActive}},
		{{ID: "private", Type: chat.Type, IsDefault: true, Status: types.ModelStatusActive}},
		{{ID: "failed", Type: chat.Type, IsBuiltin: true, IsDefault: true, Status: "download_failed"}},
	} {
		rec := &recordingPreparer{}
		err := withLibraryModels(rec, fakeModels{list: list}).PrepareKnowledgeBase(context.Background(), &types.KnowledgeBase{EmbeddingModelID: "fixed"})
		if err == nil || rec.got != "" {
			t.Fatalf("err=%v prepared=%+v", err, rec)
		}
	}
}
