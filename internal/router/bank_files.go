package router

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/gin-gonic/gin"
)

const bankFilePolicyKey = "bankspace.filePolicy"

func bankFilePolicy(space *bankspace.Service) gin.HandlerFunc {
	return func(request *gin.Context) {
		if request.Request.Method == http.MethodGet || request.Request.Method == http.MethodHead {
			request.Set(bankFilePolicyKey, space)
		}
		request.Next()
	}
}

func checkBankFile(request *gin.Context, tenantID uint64, reference, physical string, public bool) (string, bool) {
	const standardCache = "public, max-age=86400"
	const protectedCache = "private, no-store"
	value, installed := request.Get(bankFilePolicyKey)
	if !installed {
		return standardCache, true
	}
	space := value.(*bankspace.Service)
	protected, err := space.CheckOriginalFile(request.Request.Context(), tenantID, strings.TrimSpace(reference), physical, localStorageAbsDir(), public)
	if err != nil {
		request.Header("Cache-Control", protectedCache)
		status := http.StatusServiceUnavailable
		if errors.Is(err, bankspace.ErrForbidden) || errors.Is(err, bankspace.ErrNotFound) {
			status = http.StatusForbidden
		}
		request.AbortWithStatus(status)
		return "", false
	}
	if protected {
		return protectedCache, true
	}
	return standardCache, true
}
