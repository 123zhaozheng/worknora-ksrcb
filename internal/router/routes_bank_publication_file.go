package router

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/gin-gonic/gin"
)

const (
	maxTextUploadMetadata = 4096
	maxTextUploadRequest  = bankpublication.MaxTextFileBytes + maxTextUploadMetadata + 4096
)

type textUploadMetadata struct {
	RecordID    string     `json:"record_id"`
	Title       string     `json:"title"`
	ReviewerID  string     `json:"reviewer_id"`
	EffectiveAt *time.Time `json:"effective_at"`
	ExpiresAt   *time.Time `json:"expires_at"`
}

func publicationPartBytes(r io.Reader, max int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if err != nil {
		return nil, publicationMultipartError(err)
	}
	if len(b) > max {
		return nil, errPublicationLarge
	}
	return b, nil
}

func publicationMultipartError(err error) error {
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return errPublicationLarge
	}
	return bankpublication.ErrInvalid
}

// publicationTextUpload is called only after both native authorization and a
// current bank author decision. It streams two bounded MIME parts without
// ParseMultipartForm, disk buffering, external helpers, or resource fetching.
func publicationTextUpload(c *gin.Context, boundary string) (bankpublication.DraftInput, bankpublication.TextFile, error) {
	fail := func(err error) (bankpublication.DraftInput, bankpublication.TextFile, error) {
		return bankpublication.DraftInput{}, bankpublication.TextFile{}, err
	}
	if boundary == "" || len(boundary) > 70 {
		return fail(bankpublication.ErrInvalid)
	}
	if c.Request.ContentLength > maxTextUploadRequest {
		return fail(errPublicationLarge)
	}
	incoming := http.MaxBytesReader(c.Writer, c.Request.Body, maxTextUploadRequest)
	r := multipart.NewReader(incoming, boundary)
	var meta textUploadMetadata
	var file bankpublication.TextFile
	seenMetadata, seenFile := false, false
	for {
		part, err := r.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fail(publicationMultipartError(err))
		}
		disposition, p, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if err != nil || disposition != "form-data" || len(part.Header.Values("Content-Disposition")) != 1 ||
			len(part.Header.Values("Content-Transfer-Encoding")) != 0 || len(part.Header.Values("Content-Type")) > 1 {
			return fail(bankpublication.ErrInvalid)
		}
		name, hasFilename := p["filename"]
		switch p["name"] {
		case "metadata":
			if seenMetadata || hasFilename {
				return fail(bankpublication.ErrInvalid)
			}
			seenMetadata = true
			raw, err := publicationPartBytes(part, maxTextUploadMetadata)
			if err != nil {
				return fail(err)
			}
			if err := publicationJSONBytes(raw, &meta); err != nil {
				return fail(err)
			}
		case "file":
			if seenFile || !hasFilename {
				return fail(bankpublication.ErrInvalid)
			}
			seenFile = true
			raw, err := publicationPartBytes(part, bankpublication.MaxTextFileBytes)
			if err != nil {
				return fail(err)
			}
			// Validate the raw Content-Disposition name, not the basename
			// sanitization performed by Part.FileName. This is label-only.
			file, err = bankpublication.ValidateTextFile(name, part.Header.Get("Content-Type"), raw)
			clear(raw)
			if err != nil {
				return fail(err)
			}
		default:
			return fail(bankpublication.ErrInvalid)
		}
	}
	if !seenFile || !seenMetadata {
		return fail(bankpublication.ErrInvalid)
	}
	return bankpublication.DraftInput{
		RecordID: meta.RecordID, Title: meta.Title, ReviewerID: meta.ReviewerID,
		EffectiveAt: meta.EffectiveAt, ExpiresAt: meta.ExpiresAt,
	}, file, nil
}
