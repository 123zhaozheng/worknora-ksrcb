package bankread

import (
	"errors"
	"slices"
	"testing"
)

func TestScopeWindowNeverWidensAndRequiresEachAction(t *testing.T) {
	scope := Scope{TenantID: 7, LibraryID: "synthetic-library", NativeAllowed: true}
	active := map[string]activeVersion{
		"allowed":      {DocumentID: "allowed", RecordID: "record-a", Revision: 6},
		"only-search":  {DocumentID: "only-search", RecordID: "record-b", Revision: 1},
		"rule-changed": {DocumentID: "rule-changed", RecordID: "record-c", Revision: 1},
	}
	w, err := newWindow(scope, active)
	if err != nil || len(w.ids()) != 0 {
		t.Fatalf("no permissions decided: window=%+v error=%v", w, err)
	}
	if err := w.restrict(map[string]int64{"allowed": 3, "only-search": 3, "rule-changed": 3}); err != nil {
		t.Fatal(err)
	}
	if err := w.restrict(map[string]int64{"allowed": 3, "rule-changed": 4, "unpublished": 3}); err != nil {
		t.Fatal(err)
	}
	if got := w.ids(); !slices.Equal(got, []string{"allowed"}) {
		t.Fatal(got)
	}
	if err := w.restrict(map[string]int64{}); err != nil || len(w.ids()) != 0 {
		t.Fatal("an empty mandatory action cannot authorize persistence or recall", err)
	}
}

func TestCurrentStampBindsNativeScopePublicationFolderAndPolicy(t *testing.T) {
	ctx := Scope{TenantID: 7, LibraryID: "training", NativeAllowed: true}
	active := activeVersion{DocumentID: "doc", RecordID: "record", Revision: 7, FolderPath: "demo"}
	create := func(s Scope, v activeVersion, rev int64) *scopeWindow {
		t.Helper()
		w, err := newWindow(s, map[string]activeVersion{"doc": v})
		if err != nil || w.restrict(map[string]int64{"doc": rev}) != nil {
			t.Fatal(err)
		}
		return w
	}
	first := create(ctx, active, 4)
	if _, ok := first.same(create(ctx, active, 4), "doc"); !ok {
		t.Fatal("unchanged source was not found")
	}
	v := active
	v.Revision++
	a := active
	a.FolderPath = "other"
	f := ctx
	f.TenantID++
	other := ctx
	other.LibraryID = "other"
	for _, w := range []*scopeWindow{create(ctx, active, 5), create(ctx, v, 4), create(ctx, a, 4), create(f, active, 4), create(other, active, 4), nil} {
		if _, ok := first.same(w, "doc"); ok {
			t.Fatal("stale or foreign source survived")
		}
	}
	if _, err := newWindow(ctx, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("unknown publication scope was not an error", err)
	}
	ctx.NativeAllowed = false
	if _, err := newWindow(ctx, map[string]activeVersion{}); !errors.Is(err, ErrNotFound) {
		t.Fatal("native outer grant was not required", err)
	}
}
