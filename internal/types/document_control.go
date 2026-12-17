package types

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
)

// A policy is a set of independent capabilities. The low three bits are
// snapshotted when a file enters management, independent of later KB edits.
type DocumentPolicy int

const (
	ManageDates DocumentPolicy = 1 << iota
	ManageVersions
	RequireReview
	ManageAll
	DocSuggested = "suggested" // legacy scan: no change to its existing visibility
	DocPending   = "pending"
	DocReview    = "review"
	DocApproved  = "approved"
	DocWithdrawn = "withdrawn"
)

func (p DocumentPolicy) Valid() bool                 { return p >= 0 && p < 16 && p != ManageAll }
func (p DocumentPolicy) Has(bit DocumentPolicy) bool { return p&bit != 0 }
func (p DocumentPolicy) Features() DocumentPolicy {
	return p & (ManageDates | ManageVersions | RequireReview)
}

// Updated exclusively by the transactional document service. Generic GORM
// saves from asynchronous parsers must never roll back approval or dates.
type DocumentControl struct {
	DocumentFeatures DocumentPolicy  `json:"document_features,omitempty" gorm:"<-:create;default:0"`
	DocumentState    string          `json:"document_state,omitempty" gorm:"<-:create;default:''"`
	EffectiveFrom    string          `json:"effective_from,omitempty" gorm:"<-:create;default:''"`
	ValidThrough     string          `json:"valid_through,omitempty" gorm:"<-:create;default:''"`
	WithdrawnOn      string          `json:"withdrawn_on,omitempty" gorm:"<-:create;default:''"`
	ReplacedOn       string          `json:"replaced_on,omitempty" gorm:"<-:create;default:''"`
	DocumentRevision int             `json:"document_revision,omitempty" gorm:"<-:create;default:0"`
	DocumentDetails  DocumentDetails `json:"-" gorm:"serializer:json;type:text;<-:create"`
}

type DocumentDetails struct {
	Version     string `json:"version,omitempty"`
	Number      string `json:"number,omitempty"`
	Issuer      string `json:"issuer,omitempty"`
	Term        string `json:"term,omitempty"`
	Previous    string `json:"previous,omitempty"`
	Next        string `json:"next,omitempty"`
	Series      string `json:"series,omitempty"`
	UploadedBy  string `json:"uploaded_by,omitempty"`
	SubmittedBy string `json:"submitted_by,omitempty"`
	ReviewedBy  string `json:"reviewed_by,omitempty"`
	Comment     string `json:"comment,omitempty"`
}

// Pass the opt-in only to the current import, never as searchable metadata.
type documentOptInKey struct{}

func WithDocumentOptIn(ctx context.Context) context.Context {
	return context.WithValue(ctx, documentOptInKey{}, true)
}

func DocumentOptedIn(ctx context.Context) bool {
	optedIn, _ := ctx.Value(documentOptInKey{}).(bool)
	return optedIn
}

func (k *Knowledge) StartDocumentControl(p DocumentPolicy, optedIn bool, actor string) {
	// A later inventory scan must still distinguish the original uploader.
	k.DocumentDetails.UploadedBy = actor
	if p.Features() == 0 || (!optedIn && !p.Has(ManageAll)) {
		return
	}
	k.DocumentControl = DocumentControl{DocumentFeatures: p.Features(), DocumentState: DocPending, DocumentDetails: DocumentDetails{UploadedBy: actor}}
}

func (d DocumentControl) Locked() bool {
	return d.DocumentState == DocReview || d.DocumentState == DocApproved || d.DocumentState == DocWithdrawn
}

var bankZone = time.FixedZone("Asia/Shanghai", 8*60*60)

func BankDay(t time.Time) string { return t.In(bankZone).Format(time.DateOnly) }
func Today() string              { return BankDay(time.Now()) }

// End dates are inclusive. A successor cuts off the predecessor at the
// beginning of its first day. An expired successor never revives an old rule.
func (d DocumentControl) Current(day string) bool {
	switch d.DocumentState {
	case "", DocSuggested:
		return true
	case DocWithdrawn:
		if d.WithdrawnOn == "" || day >= d.WithdrawnOn {
			return false
		}
		fallthrough
	case DocApproved:
		return d.EffectiveFrom <= day && (d.ValidThrough == "" || d.ValidThrough >= day) && (d.ReplacedOn == "" || d.ReplacedOn > day)
	}
	return false
}

// CurrentDocumentSQL also supports raw gallery queries with table aliases.
func CurrentDocumentSQL(alias string, day string) (string, []any) {
	// Only constant aliases supplied by the repository are used here.
	predicate := strings.ReplaceAll(`(@document_state IN ('','suggested') OR
 ((@document_state='approved' OR (@document_state='withdrawn' AND @withdrawn_on>?)) AND @effective_from<=? AND (@valid_through='' OR @valid_through>=?)
 AND (@replaced_on='' OR @replaced_on>?)))`, "@", alias)
	return predicate, []any{day, day, day, day}
}

func CurrentDocuments(alias string, day string) func(*gorm.DB) *gorm.DB {
	predicate, args := CurrentDocumentSQL(alias, day)
	return func(db *gorm.DB) *gorm.DB { return db.Where(predicate, args...) }
}

func (doc *Knowledge) ReaderVisible(day string) bool {
	if doc.Type == KnowledgeTypeManual {
		meta, err := doc.ManualMetadata()
		if err != nil || meta == nil || meta.Status != ManualKnowledgeStatusPublish {
			return false
		}
	}
	return doc.Current(day) && doc.EnableStatus != "disabled" && doc.ParseStatus != "draft" &&
		doc.ParseStatus != ParseStatusDeleting && doc.ParseStatus != ParseStatusCancelled
}

func ReaderDocumentSQL(alias, day string) (string, []any) {
	predicate, args := CurrentDocumentSQL(alias, day)
	predicate += " AND COALESCE(" + alias + "enable_status, '') <> 'disabled' AND COALESCE(" + alias + "parse_status, '') NOT IN (?, ?, ?)"
	predicate += " AND (COALESCE(" + alias + "type, '') <> ? OR " + alias + "metadata ->> 'status' = ?)"
	return "(" + predicate + ")", append(args, "draft", ParseStatusDeleting, ParseStatusCancelled, KnowledgeTypeManual, ManualKnowledgeStatusPublish)
}

type ReaderFieldPolicy interface {
	LimitReaderFields(context.Context, []*Knowledge) error
}

// DocumentFilter is optional. It is resolved against the authenticated
// principal before switching a shared request to the owner's tenant.
// SQL aliases are constant repository literals, never request values.
type DocumentFilter interface {
	SQL(alias string) (string, []any)
	Allows(*Knowledge) bool
}

type DocumentFilterProvider interface {
	ReaderFilter(context.Context) DocumentFilter
}

type documentFilterKey struct{}

func WithDocumentFilter(ctx context.Context, provider any) context.Context {
	if _, ok := ctx.Value(documentFilterKey{}).(DocumentFilter); ok {
		return ctx
	}
	if p, ok := provider.(DocumentFilterProvider); ok {
		return context.WithValue(ctx, documentFilterKey{}, p.ReaderFilter(ctx))
	}
	return ctx
}

func DocumentFilterFrom(ctx context.Context) DocumentFilter {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(documentFilterKey{}).(DocumentFilter)
	return f
}

func FilterDocuments(alias string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		if f := DocumentFilterFrom(q.Statement.Context); f != nil {
			sql, args := f.SQL(alias)
			return q.Where(sql, args...)
		}
		return q
	}
}

type readerVisibilityKey struct{}

func WithReaderVisibility(ctx context.Context) context.Context {
	return context.WithValue(ctx, readerVisibilityKey{}, true)
}

func ReaderVisibility(ctx context.Context) bool {
	enabled, _ := ctx.Value(readerVisibilityKey{}).(bool)
	return enabled
}
