// Package bankaccess is a subtractive authorization boundary for intentionally
// provisioned controlled libraries. Native permission and publication
// eligibility must be proven separately by the service invoking this package.
package bankaccess

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

type Action string

const (
	Catalog      Action = "catalog"
	ReadDerived  Action = "read_derived"
	ReadOriginal Action = "read_original"
	Search       Action = "search"
	Cite         Action = "cite"
	Download     Action = "download"
	Share        Action = "share"
	Print        Action = "print"
	Author       Action = "author"
	Review       Action = "review"
)

var (
	ErrInvalid     = errors.New("invalid controlled policy scope")
	ErrDenied      = errors.New("controlled operation unavailable")
	ErrUnavailable = errors.New("bank policy unavailable")
	ErrConflict    = errors.New("bank policy revision changed")
)

// Resource coordinates come from native authorization and the publication
// store, never directly from an HTTP field. FolderKnown distinguishes the
// root directory from a directory record which wasn't fetched.
type Resource struct {
	TenantID      uint64
	KBID          string
	DocID         string
	Version       int64
	NativeAllowed bool
	FolderID      string
	FolderKnown   bool
}

type Decision struct {
	Controlled bool   `json:"controlled"`
	Allowed    bool   `json:"allowed"`
	Revision   int64  `json:"policy_revision"`
	Reason     string `json:"-"`
	proof      *decisionProof
}

type Actor struct {
	TenantID uint64
	UserID   string
	Role     types.TenantRole
}

// requestActorKey intentionally is not part of the native clone allowlist.
// Losing this positive admission proof on a detach cannot expand access.
type requestActorKey struct{}
type admissionSeal struct{ marker byte }

type requestAdmission struct {
	actor  Actor
	denial bool
	seal   *admissionSeal
}

func nativeWebActor(ctx context.Context) (Actor, bool) {
	if ctx == nil || types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb {
		return Actor{}, false
	}
	c, hasCaller := ctx.Value(types.CallerContextKey).(types.Caller)
	p, hasPrincipal := ctx.Value(types.PrincipalContextKey).(types.Principal)
	if !hasCaller || !hasPrincipal || c.TenantID == 0 || !validIdentifier(c.UserID) ||
		!c.Role.IsValid() || p.Type != types.PrincipalWebUser || p.ID != c.UserID || p.ActingVia != "" {
		return Actor{}, false
	}
	if _, api := types.TenantAPIKeyScopeFromContext(ctx); api {
		return Actor{}, false
	}
	return Actor{TenantID: c.TenantID, UserID: c.UserID, Role: c.Role}, true
}

// BindInteractiveRequest is reserved for the synchronous native HTTP auth
// pipeline. Do not call it when starting a task, in an Agent or after a detach.
func BindInteractiveRequest(ctx context.Context) context.Context {
	a, verified := nativeWebActor(ctx)
	if !verified {
		return ctx
	}
	if _, alreadyBound := ctx.Value(requestActorKey{}).(requestAdmission); alreadyBound {
		return ctx
	}
	return context.WithValue(ctx, requestActorKey{}, requestAdmission{actor: a, seal: &admissionSeal{marker: 1}})
}

// WithoutHumanAccess rejects implicit human grants on a delegated execution
// path without altering the native principal or ordinary permissions.
func WithoutHumanAccess(ctx context.Context) context.Context {
	return context.WithValue(ctx, requestActorKey{}, requestAdmission{denial: true})
}

// ActorFromContext resolves the raw verified Web principal and its identical,
// request-local admission. It is not a membership or content grant.
func ActorFromContext(ctx context.Context) (Actor, bool) {
	a, verified := nativeWebActor(ctx)
	if !verified {
		return Actor{}, false
	}
	accepted, ok := ctx.Value(requestActorKey{}).(requestAdmission)
	if !ok || accepted.denial || accepted.actor != a {
		return Actor{}, false
	}
	return a, true
}

func requestSeal(ctx context.Context) *admissionSeal {
	if ctx == nil {
		return nil
	}
	v, ok := ctx.Value(requestActorKey{}).(requestAdmission)
	if !ok || v.denial {
		return nil
	}
	return v.seal
}

func validAction(a Action) bool {
	switch a {
	case Catalog, ReadDerived, ReadOriginal, Search, Cite, Download, Share, Print, Author, Review:
		return true
	default:
		return false
	}
}

func requestedResourceOK(r Resource, a Action) bool {
	if r.TenantID == 0 || !validIdentifier(r.KBID) || !validAction(a) {
		return false
	}
	if r.DocID == "" {
		return r.Version == 0 && !r.FolderKnown && r.FolderID == "" &&
			(a == Catalog || a == Search || a == Author || a == Review)
	}
	return a != Catalog && r.Version > 0 && validIdentifier(r.DocID) &&
		(!r.FolderKnown && r.FolderID == "" || r.FolderKnown && validFolder(r.FolderID))
}

func validIdentifier(v string) bool {
	return v != "" && v != "*" && len(v) <= 128 && v == strings.TrimSpace(v) &&
		utf8.ValidString(v) && !strings.ContainsAny(v, "/\\") && strings.IndexFunc(v, unicode.IsControl) < 0
}

func validFolder(path string) bool {
	if path == "" {
		return true
	}
	if len(path) > 1024 {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == "." || part == ".." || !validIdentifier(part) {
			return false
		}
	}
	return true
}
