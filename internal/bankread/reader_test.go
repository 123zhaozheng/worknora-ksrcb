package bankread

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type trialAuthority struct {
	policy   int64
	noCite   bool
	deny     bool
	outage   bool
	released []operation
}

func (a *trialAuthority) marked(_ context.Context, s Scope) (bool, error) {
	return s.LibraryID == "fixture-kb", nil
}
func (a *trialAuthority) decide(_ context.Context, s Scope, input []activeVersion, op operation) ([]decision, error) {
	result := make([]decision, len(input))
	for i, v := range input {
		result[i] = decision{Policy: a.policy, Allowed: s.NativeAllowed && !a.deny &&
			(op == catalog || v.DocumentID == "visible" && !(op == cite && a.noCite)), Receipt: op}
	}
	return result, nil
}
func (a *trialAuthority) release(_ context.Context, ds []decision) error {
	if a.outage {
		return errors.New("audit unavailable")
	}
	for _, d := range ds {
		a.released = append(a.released, d.Receipt.(operation))
	}
	return nil
}

func (a *trialAuthority) recordDenial(context.Context, decision) {}

type trialStore struct {
	pinned map[string]activeVersion
	seen   []string
	calls  int
	rows   []bodyRow
	mut    func()
}

func (s *trialStore) active(context.Context, Scope) (map[string]activeVersion, error) {
	return s.pinned, nil
}
func (s *trialStore) activeOne(_ context.Context, _ Scope, d string) (activeVersion, bool, error) {
	a, ok := s.pinned[d]
	return a, ok, nil
}
func (s *trialStore) list(_ context.Context, _ Scope, ids []string, _ int) ([]metaRow, error) {
	s.seen = slices.Clone(ids)
	return []metaRow{s.rows[0].metaRow, s.rows[1].metaRow, s.rows[2].metaRow}, nil
}
func (s *trialStore) find(_ context.Context, _ Scope, ids []string, _ string, _ int) ([]bodyRow, error) {
	s.seen = slices.Clone(ids)
	s.calls++
	if s.mut != nil {
		s.mut()
	}
	return s.rows, nil
}
func (s *trialStore) view(_ context.Context, _ Scope, id, _ string, _, _ int) ([]bodyRow, error) {
	s.seen = []string{id}
	s.calls++
	if s.mut != nil {
		s.mut()
	}
	return s.rows[:1], nil
}

func fixture() (Reader, Scope, *trialStore, *trialAuthority) {
	scope := Scope{TenantID: 9, LibraryID: "fixture-kb", Title: "合成用知识库", NativeAllowed: true}
	store := &trialStore{
		pinned: map[string]activeVersion{
			"visible":   {DocumentID: "visible", RecordID: "first", Revision: 7, FolderPath: "root"},
			"protected": {DocumentID: "protected", RecordID: "second", Revision: 8, FolderPath: "other"},
		},
		rows: []bodyRow{
			{metaRow: metaRow{9, "fixture-kb", "visible", "合成见证"}, ChunkID: "part", ChunkVersion: 2, Content: "本句是合成柜面示例。"},
			{metaRow: metaRow{9, "fixture-kb", "protected", "not in allow-list"}, ChunkID: "not-allowed", Content: "excluded"},
			{metaRow: metaRow{77, "other", "visible", "incorrect native row"}, ChunkID: "unrelated", Content: "excluded"},
		},
	}
	policy := &trialAuthority{policy: 63}
	return Reader{store: store, authority: policy}, scope, store, policy
}

func TestActualLookupGetsOnlyNarrowedIDsAndCannotReleaseWrongNativeRow(t *testing.T) {
	reader, scope, store, authority := fixture()
	ctx := context.Background()
	hits, err := reader.Search(ctx, scope, "柜面")
	if err != nil || len(hits) != 1 || hits[0].Source.ID != "visible" || hits[0].Policy != 63 ||
		hits[0].Publication != 7 || hits[0].ChunkVersion != 2 || !slices.Equal(store.seen, []string{"visible"}) ||
		!slices.Equal(authority.released, []operation{search, derived, cite}) {
		t.Fatalf("out=%+v ids=%v receipts=%v err=%v", hits, store.seen, authority.released, err)
	}
	authority.noCite = true
	empty, err := reader.Search(ctx, scope, "柜面")
	if err != nil || empty == nil || len(empty) != 0 || store.calls != 1 {
		t.Fatalf("empty authorize window widened: %+v %v", empty, err)
	}
	store.pinned = nil
	if _, err := reader.Search(ctx, scope, "柜面"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unknown publication treated as empty: %v", err)
	}
}

func TestReadDistinguishesStaleProofFromRevocationAndReceiptOutages(t *testing.T) {
	ctx := context.Background()
	reader, scope, store, authority := fixture()
	pin := Pin{Policy: 63, Publication: 7, ChunkVersion: 2}
	got, err := reader.Read(ctx, scope, "visible", "part", pin, 1)
	if err != nil || got.Representation != "derived_text" || got.Page != 0 || got.Text != "本句是合成柜面示例。" {
		t.Fatalf("page=%+v err=%v", got, err)
	}
	stale := pin
	stale.Policy--
	if _, err := reader.Read(ctx, scope, "visible", "part", stale, 1); !errors.Is(err, ErrStale) || store.calls != 1 {
		t.Fatalf("stale policy reached text: %v", err)
	}
	stale = pin
	stale.ChunkVersion--
	if _, err := reader.Read(ctx, scope, "visible", "part", stale, 1); !errors.Is(err, ErrStale) {
		t.Fatalf("stale chunk pointer opened: %v", err)
	}
	authority.outage = true
	if got, err := reader.Read(ctx, scope, "visible", "part", pin, 1); !errors.Is(err, ErrUnavailable) || got.Text != "" {
		t.Fatalf("required receipt failure exposed page: %+v %v", got, err)
	}
	authority.outage = false
	store.mut = func() { authority.deny = true }
	if got, err := reader.Read(ctx, scope, "visible", "part", pin, 1); !errors.Is(err, ErrNotFound) || got.Text != "" {
		t.Fatalf("revoked while text loading: %+v %v", got, err)
	}
}

func TestSearchDropsChangedPublicationAfterRecall(t *testing.T) {
	r, scope, store, _ := fixture()
	store.mut = func() {
		v := store.pinned["visible"]
		v.Revision++
		store.pinned["visible"] = v
	}
	hits, err := r.Search(context.Background(), scope, "柜面")
	if err != nil || len(hits) != 0 || store.calls != 1 {
		t.Fatalf("changed release appeared: %+v %v", hits, err)
	}
}
