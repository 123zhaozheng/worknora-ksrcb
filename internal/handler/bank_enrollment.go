package handler

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// EnableBankEnrollment is called by bank router construction only. A missing
// DB is intentionally not interpreted as "fall back to upstream registration".
func (h *AuthHandler) EnableBankEnrollment(db *gorm.DB) {
	h.bank = &bankenrollment.Store{DB: db, AllowFirstAdmin: os.Getenv("KXZ_ALLOW_FIRST_ADMIN") == "true"}
}

// BankEnrollment returns the registration store with native tenant
// provisioning bound, or nil when bank registration is not enabled. Resolve it
// before acquiring a DB write transaction (including the SQLite
// single-connection deployment); only tenant-local rows then use the tx.
func (h *AuthHandler) BankEnrollment(ctx context.Context) *bankenrollment.Store {
	if h == nil || h.bank == nil {
		return nil
	}
	return h.provisioning(ctx)
}

func (h *AuthHandler) provisioning(ctx context.Context) *bankenrollment.Store {
	s := *h.bank
	quota := service.ResolveDefaultTenantStorageQuota(ctx, h.systemSettingSvc)
	s.CreatePartition = func(ctx context.Context, tx *gorm.DB, name string) (uint64, error) {
		native := service.NewTenantService(repository.NewTenantRepository(tx), repository.NewStorageBackendRepository(tx), nil)
		tenant, err := native.CreateTenant(ctx, &types.Tenant{Name: name, StorageQuota: quota})
		if err != nil {
			return 0, err
		}
		return tenant.ID, nil
	}
	return &s
}

func bankFailure(c *gin.Context, err error) {
	code := http.StatusServiceUnavailable
	msg := "登记服务暂时不可用，请稍后再试"
	switch {
	case errors.Is(err, bankenrollment.ErrSetupLocked):
		code = http.StatusForbidden
		msg = err.Error()
	case errors.Is(err, bankenrollment.ErrApplication), errors.Is(err, bankenrollment.ErrDuplicate):
		code = http.StatusConflict
		msg = err.Error()
	case errors.Is(err, bankenrollment.ErrDepartment):
		code = http.StatusBadRequest
		msg = err.Error()
	}
	c.AbortWithStatusJSON(code, gin.H{"success": false, "message": msg})
}

func (h *AuthHandler) bankReady(c *gin.Context) bool {
	if h.bank == nil || h.bank.DB == nil {
		bankFailure(c, gorm.ErrInvalidDB)
		return false
	}
	return true
}

// registerBank answers POST /auth/register (contract §3.2): first_admin and
// active accounts can log in immediately; pending applications return their
// unguessable application id and the approver they were routed to.
func (h *AuthHandler) registerBank(c *gin.Context, req types.RegisterRequest) {
	if !h.bankReady(c) {
		return
	}
	out, err := h.provisioning(c.Request.Context()).Register(c.Request.Context(), req)
	if err != nil {
		bankFailure(c, err)
		return
	}
	body := gin.H{"success": true, "registration_status": out.Status}
	if out.ApplicationID != "" {
		body["application_id"] = out.ApplicationID
	}
	if out.Approver != nil {
		body["approver"] = out.Approver
	}
	c.JSON(http.StatusCreated, body)
}
