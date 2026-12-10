package bankread

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Register mounts only the explicit controlled sync web routes. The router
// must install both native guards and the authenticated interactive binding.
// It must not add API-key permission or broad wildcard admission.
func Register(v1 *gin.RouterGroup, db *gorm.DB, viewer, kbRead gin.HandlerFunc, grant NativeGrant, native NativeCatalog) {
	if db == nil {
		return
	}
	register(v1, liveReader(db), viewer, kbRead, grant, native)
}
