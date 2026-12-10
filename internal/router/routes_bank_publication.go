package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// BankPublicationOptions binds independent native access, interactive actor,
// and current policy. Do not use route/JSON input to manufacture callbacks.
type BankPublicationOptions struct {
	DB         *gorm.DB
	Native     interfaces.KnowledgeService
	ReadGuard  gin.HandlerFunc
	WriteGuard gin.HandlerFunc
	Actor      func(context.Context) (tenant uint64, user string, ok bool)
	Grants     func(context.Context, bankpublication.Scope) (author bool, review bool, controlled bool, err error)
	Authorize  bankpublication.AuthorizeMutation
	// Reviewers lists colleagues allowed to review the library; optional.
	Reviewers func(context.Context, bankpublication.Scope) (any, error)
}

type publicationNative interface {
	DispatchBankPublication(context.Context, bankpublication.Store, bankpublication.Scope, string, int64) error
}

type bankQueueRow struct {
	bankpublication.Version
	Active       bool `json:"active"`
	CanSubmit    bool `json:"can_submit"`
	CanReview    bool `json:"can_review"`
	CanWithdraw  bool `json:"can_withdraw"`
	CanReconcile bool `json:"can_reconcile"`
}

const maxDraftJSON = 7*bankpublication.MaxTextBytes + 2048

var errPublicationLarge = errors.New("publication body too large")
var errPublicationMedia = errors.New("publication content type unsupported")

// RegisterBankPublicationRoutes expects the secured v1 router group. No
// generic native ingestion, reader, or document APIs are registered here.
func RegisterBankPublicationRoutes(r *gin.RouterGroup, opts BankPublicationOptions) {
	if r == nil || opts.DB == nil || opts.ReadGuard == nil || opts.WriteGuard == nil ||
		opts.Actor == nil || opts.Grants == nil || opts.Authorize == nil {
		return
	}
	native, ok := opts.Native.(publicationNative)
	if !ok {
		return
	}
	store := bankpublication.Store{DB: opts.DB, Authorize: opts.Authorize}
	base := "/knowledge-bases/:id/bank-publication"
	scopeFor := func(c *gin.Context, needed types.OrgMemberRole) (bankpublication.Scope, bool, bool, bool) {
		c.Header("Cache-Control", "private, no-store")
		ctx := c.Request.Context()
		tenant, user, human := opts.Actor(ctx)
		kbID := c.Param("id")
		grant, ok := middleware.KBAccessFromContext(c)
		if !human || !ok || grant.KnowledgeBase == nil ||
			grant.KnowledgeBase.ID != kbID || grant.KnowledgeBase.TenantID != tenant ||
			grant.Caller.TenantID != tenant || grant.Caller.UserID != user ||
			!access.HasKBGrant(ctx, kbID, tenant, needed) {
			publicationError(c, bankpublication.ErrDenied)
			return bankpublication.Scope{}, false, false, false
		}
		sc := bankpublication.Scope{TenantID: tenant, KBID: kbID, ActorID: user}
		author, review, controlled, err := opts.Grants(ctx, sc)
		if err != nil {
			publicationError(c, err)
			return sc, false, false, false
		}
		if !controlled {
			publicationError(c, bankpublication.ErrMissing)
			return sc, false, false, false
		}
		if !author && !review {
			publicationError(c, bankpublication.ErrDenied)
			return sc, false, false, false
		}
		return sc, author, review, true
	}
	capabilities := func(v bankpublication.Version, sc bankpublication.Scope, author, review, active bool) bankQueueRow {
		authored := author && sc.ActorID == v.AuthorID
		assigned := review && sc.ActorID == v.ReviewerID && v.ReviewerID != v.AuthorID
		unexpired := v.ExpiresAt == nil || time.Now().UTC().Before(*v.ExpiresAt)
		return bankQueueRow{
			Version: v, Active: active,
			CanSubmit:    authored && unexpired && (v.Status == bankpublication.Draft || v.Status == bankpublication.Returned),
			CanReview:    assigned && unexpired && v.Status == bankpublication.Submitted,
			CanWithdraw:  authored && v.Status != bankpublication.Superseded && v.Status != bankpublication.Withdrawn,
			CanReconcile: assigned && unexpired && v.Status == bankpublication.Indexing,
		}
	}
	writeRow := func(c *gin.Context, sc bankpublication.Scope, v bankpublication.Version, author, review bool, status int) {
		a2, r2, marked, err := opts.Grants(c.Request.Context(), sc)
		if err != nil {
			publicationError(c, err)
			return
		}
		if !marked || author != a2 || review != r2 {
			publicationError(c, bankpublication.ErrDenied)
			return
		}
		isActive := false
		if v.Status == bankpublication.Published {
			_, ok, err := bankpublication.ActiveVersionFor(c.Request.Context(), opts.DB, sc.TenantID, sc.KBID, v.NativeID)
			if err != nil {
				publicationError(c, err)
				return
			}
			isActive = ok
		}
		c.JSON(status, gin.H{"success": true, "data": capabilities(v, sc, author, review, isActive)})
	}
	r.GET(base, opts.ReadGuard, func(c *gin.Context) {
		sc, author, review, ok := scopeFor(c, types.OrgRoleViewer)
		if !ok {
			return
		}
		ctx := c.Request.Context()
		records, err := store.List(ctx, sc, author, review)
		if err != nil {
			publicationError(c, err)
			return
		}
		active, err := bankpublication.ActiveVersions(ctx, opts.DB, sc.TenantID, sc.KBID)
		if err != nil {
			publicationError(c, err)
			return
		}
		// A downgrade during the queue query must not leak the earlier scope.
		a2, r2, marked, err := opts.Grants(ctx, sc)
		if err != nil {
			publicationError(c, err)
			return
		}
		if !marked || author != a2 || review != r2 {
			publicationError(c, bankpublication.ErrDenied)
			return
		}
		rows := make([]bankQueueRow, 0, len(records))
		for _, v := range records {
			_, isActive := active[v.NativeID]
			rows = append(rows, capabilities(v, sc, author, review, isActive))
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"can_author": author, "can_upload_text": author, "rows": rows}})
	})
	r.POST(base, opts.WriteGuard, func(c *gin.Context) {
		sc, author, review, ok := scopeFor(c, types.OrgRoleEditor)
		if !ok {
			return
		}
		if !author {
			publicationError(c, bankpublication.ErrDenied)
			return
		}
		mediaType, params, mediaErr := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if mediaErr != nil {
			publicationError(c, errPublicationMedia)
			return
		}
		ctx, key := c.Request.Context(), c.GetHeader("Idempotency-Key")
		var v bankpublication.Version
		var fresh bool
		var err error
		switch mediaType {
		case "application/json":
			var in bankpublication.DraftInput
			if err = publicationJSON(c, maxDraftJSON, &in); err == nil {
				v, fresh, err = store.Create(ctx, sc, key, in)
			}
		case "multipart/form-data":
			var in bankpublication.DraftInput
			var file bankpublication.TextFile
			if in, file, err = publicationTextUpload(c, params["boundary"]); err == nil {
				v, fresh, err = store.CreateFile(ctx, sc, key, in, file)
			}
		default:
			err = errPublicationMedia
		}
		if err != nil {
			publicationError(c, err)
			return
		}
		code := http.StatusOK
		if fresh {
			code = http.StatusCreated
		}
		writeRow(c, sc, v, author, review, code)
	})
	if opts.Reviewers != nil {
		r.GET(base+"/reviewers", opts.WriteGuard, func(c *gin.Context) {
			sc, author, _, ok := scopeFor(c, types.OrgRoleEditor)
			if !ok {
				return
			}
			if !author {
				publicationError(c, bankpublication.ErrDenied)
				return
			}
			list, err := opts.Reviewers(c.Request.Context(), sc)
			if err != nil {
				publicationError(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
		})
	}
	for _, action := range []bankpublication.Action{bankpublication.Submit, bankpublication.Approve, bankpublication.Return, bankpublication.Withdraw, bankpublication.Reconcile} {
		r.POST(base+"/:record/versions/:version/"+string(action), opts.WriteGuard, func(c *gin.Context) {
			sc, author, review, ok := scopeFor(c, types.OrgRoleEditor)
			if !ok {
				return
			}
			if ((action == bankpublication.Submit || action == bankpublication.Withdraw) && !author) ||
				((action == bankpublication.Approve || action == bankpublication.Return || action == bankpublication.Reconcile) && !review) {
				publicationError(c, bankpublication.ErrDenied)
				return
			}
			var in struct {
				ExpectedRevision int64  `json:"expected_revision"`
				Reason           string `json:"reason"`
			}
			if err := publicationJSON(c, 8192, &in); err != nil {
				publicationError(c, err)
				return
			}
			n, err := strconv.ParseInt(c.Param("version"), 10, 64)
			if err != nil || n <= 0 || in.ExpectedRevision <= 0 {
				publicationError(c, bankpublication.ErrInvalid)
				return
			}
			ctx := c.Request.Context()
			record := c.Param("record")
			v, err := store.Apply(ctx, sc, record, n, in.ExpectedRevision, action, in.Reason)
			// Missing task or lost queue acknowledgement can be retried on an
			// authorized indexing version without duplicating native rows.
			if (err == nil && action == bankpublication.Approve && v.Status == bankpublication.Indexing) ||
				(action == bankpublication.Reconcile && errors.Is(err, bankpublication.ErrPending)) {
				if dispatchErr := native.DispatchBankPublication(ctx, store, sc, record, n); dispatchErr != nil {
					publicationError(c, dispatchErr)
					return
				}
			}
			if err != nil {
				publicationError(c, err)
				return
			}
			code := http.StatusOK
			if v.Status == bankpublication.Indexing {
				code = http.StatusAccepted
			}
			writeRow(c, sc, v, author, review, code)
		})
	}
}

func publicationJSON(c *gin.Context, size int64, dest any) error {
	t, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || t != "application/json" {
		return errPublicationMedia
	}
	if c.Request.ContentLength > size {
		return errPublicationLarge
	}
	b, err := io.ReadAll(io.LimitReader(c.Request.Body, size+1))
	if err != nil {
		return bankpublication.ErrInvalid
	}
	if int64(len(b)) > size {
		return errPublicationLarge
	}
	return publicationJSONBytes(b, dest)
}

func publicationJSONBytes(b []byte, dest any) error {
	if !utf8.Valid(b) {
		return bankpublication.ErrInvalid
	}
	// Reject null and non-object root values, unknown keys and extra values.
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return bankpublication.ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		return bankpublication.ErrInvalid
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return bankpublication.ErrInvalid
	}
	return nil
}

func publicationError(c *gin.Context, err error) {
	code, id := http.StatusServiceUnavailable, "publication_unavailable"
	switch {
	case errors.Is(err, bankpublication.ErrDenied):
		code, id = http.StatusForbidden, "publication_forbidden"
	case errors.Is(err, bankpublication.ErrMissing):
		code, id = http.StatusNotFound, "publication_not_found"
	case errors.Is(err, bankpublication.ErrInvalid):
		code, id = http.StatusBadRequest, "publication_invalid"
	case errors.Is(err, errPublicationLarge), errors.Is(err, bankpublication.ErrTextFileTooLarge):
		code, id = http.StatusRequestEntityTooLarge, "publication_too_large"
	case errors.Is(err, errPublicationMedia), errors.Is(err, bankpublication.ErrTextFileMedia):
		code, id = http.StatusUnsupportedMediaType, "publication_media_unsupported"
	case errors.Is(err, bankpublication.ErrPending):
		code, id = http.StatusConflict, "publication_not_ready"
	case errors.Is(err, bankpublication.ErrConflict):
		code, id = http.StatusConflict, "publication_conflict"
	}
	c.AbortWithStatusJSON(code, gin.H{"success": false, "code": id})
}
