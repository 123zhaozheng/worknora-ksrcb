package bankcompat

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Register mounts exactly one ordinary native lexical route. The outer router
// must put it under native authentication and request-local interactive
// admission; this adapter never binds or recreates that authority.
func Register(v1 *gin.RouterGroup, db *gorm.DB, viewer gin.HandlerFunc) bool {
	if v1 == nil || db == nil || db.Config == nil || viewer == nil {
		return false
	}
	repo := newRepository(db)
	v1.POST("/bank/ordinary/search", viewer, func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		ctx := c.Request.Context()
		if _, ok := bankaccess.ActorFromContext(ctx); !ok {
			reply(c, nil, errDenied)
			return
		}
		if c.Request.URL.RawQuery != "" || c.Request.Body == nil || c.ContentType() != "application/json" {
			reply(c, nil, errInvalid)
			return
		}
		wanted, err := parse(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
		if err != nil {
			reply(c, nil, err)
			return
		}
		out, err := repo.search(ctx, wanted)
		reply(c, out, err)
	})
	return true
}

func parse(body io.Reader) (selection, error) {
	var in input
	d := json.NewDecoder(body)
	if next, err := d.Token(); err != nil || next != json.Delim('{') {
		return selection{}, errInvalid
	}
	var seen uint8
	for d.More() {
		next, err := d.Token()
		if err != nil {
			return selection{}, errInvalid
		}
		switch next {
		case "kb_ids":
			if seen&1 != 0 || d.Decode(&in.KBIDs) != nil {
				return selection{}, errInvalid
			}
			seen |= 1
		case "query":
			if seen&2 != 0 || d.Decode(&in.Query) != nil {
				return selection{}, errInvalid
			}
			seen |= 2
		default:
			return selection{}, errInvalid
		}
	}
	if next, err := d.Token(); err != nil || next != json.Delim('}') || seen != 3 || d.Decode(new(any)) != io.EOF {
		return selection{}, errInvalid
	}
	return validate(in)
}

func reply(c *gin.Context, rows []hit, err error) {
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
		return
	}
	status, code := http.StatusServiceUnavailable, "scope_unavailable"
	switch {
	case errors.Is(err, errInvalid):
		status, code = http.StatusBadRequest, "invalid_request"
	case errors.Is(err, errDenied):
		status, code = http.StatusNotFound, "scope_not_available"
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "code": code, "message": code})
}
