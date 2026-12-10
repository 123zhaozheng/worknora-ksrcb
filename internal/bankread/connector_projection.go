package bankread

import (
	"context"
	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"gorm.io/gorm"
)

// A different authority than web. The unchanged Reader narrows active published
// versions BEFORE retrieval, rechecks after, and releases only audited native text.
type applicationAuthority struct {
	tx  *gorm.DB
	app bankaccess.PublishedApp
}

func (a applicationAuthority) marked(ctx context.Context, s Scope) (bool, error) {
	owner, kb, e := a.app.Coordinates(ctx, a.tx)
	return owner == s.TenantID && kb == s.LibraryID, e
}
func (a applicationAuthority) decide(ctx context.Context, s Scope, vs []activeVersion, op operation) ([]decision, error) {
	rs := make([]bankaccess.Resource, len(vs))
	for i, v := range vs {
		rs[i] = bankaccess.Resource{TenantID: s.TenantID, KBID: s.LibraryID, DocID: v.DocumentID, Version: v.Revision, FolderID: v.FolderPath, FolderKnown: v.DocumentID != "", NativeAllowed: true}
	}
	ds, e := a.app.Decide(ctx, a.tx, rs, bankaccess.Action(op))
	if e != nil {
		return nil, e
	}
	out := make([]decision, len(ds))
	for i, d := range ds {
		out[i] = decision{d.Allow, d.Revision, d}
	}
	return out, nil
}
func (a applicationAuthority) release(ctx context.Context, xs []decision) error {
	ds := make([]bankaccess.PublishedAppDecision, len(xs))
	for i, x := range xs {
		d, ok := x.Receipt.(bankaccess.PublishedAppDecision)
		if !ok || !x.Allowed || !d.Allow || d.Revision != x.Policy {
			return ErrNotFound
		}
		ds[i] = d
	}
	return a.app.Release(ctx, a.tx, ds)
}
func (a applicationAuthority) recordDenial(context.Context, decision) {}
func ApplicationProjection(ctx context.Context, tx *gorm.DB, app bankaccess.PublishedApp, tool, id, term string, publication, policy int64, page int) (any, error) {
	if !app.Matches(tool) {
		return nil, ErrNotFound
	}
	owner, kb, e := app.Coordinates(ctx, tx)
	if e != nil {
		return nil, e
	}
	s := Scope{TenantID: owner, LibraryID: kb, Title: "published", NativeAllowed: true}
	r := Reader{authority: applicationAuthority{tx, app}, store: nativeStoreFor(tx, livePublication{db: tx}, bankpublication.NativeChannel)}
	switch tool {
	case "list_published_documents":
		return r.List(ctx, s)
	case "search_published":
		return r.Search(ctx, s, term)
	case "read_published_excerpt":
		return r.Read(ctx, s, id, "", Pin{Publication: publication, Policy: policy}, page)
	}
	return nil, ErrNotFound
}
