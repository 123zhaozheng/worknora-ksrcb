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

// Resolve configuration before acquiring the DB write transaction (including
// the SQLite single-connection deployment). Only tenant-local rows use tx.
func (h *AuthHandler) provisioning(ctx context.Context) *bankenrollment.Store {
	s := *h.bank
	quota := service.ResolveDefaultTenantStorageQuota(ctx, h.systemSettingSvc)
	s.CreatePartition = func(ctx context.Context, tx *gorm.DB, name string) (uint64, error) {
		native := service.NewTenantService(repository.NewTenantRepository(tx), repository.NewStorageBackendRepository(tx), nil)
		tenant, err := native.CreateTenant(ctx, &types.Tenant{Name: name + "的个人资料", StorageQuota: quota})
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
	case errors.Is(err, bankenrollment.ErrForbidden), errors.Is(err, bankenrollment.ErrSetupLocked):
		code = http.StatusForbidden
		msg = err.Error()
	case errors.Is(err, bankenrollment.ErrApplication), errors.Is(err, bankenrollment.ErrDuplicate):
		code = http.StatusConflict
		msg = err.Error()
	case errors.Is(err, bankenrollment.ErrName), errors.Is(err, bankenrollment.ErrDepartment):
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

func (h *AuthHandler) registerBank(c *gin.Context, req types.RegisterRequest) {
	if !h.bankReady(c) {
		return
	}
	state, err := h.provisioning(c.Request.Context()).Register(c.Request.Context(), req)
	if err != nil {
		bankFailure(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "registration_status": state})
}

// The route guard is supplemented by a fresh system-admin lookup in Store;
// an API-key principal may never verify an employee or access the directory.
func (h *AuthHandler) bankAdmin(c *gin.Context) (string, bool) {
	if !h.bankReady(c) {
		return "", false
	}
	ctx := c.Request.Context()
	uid, ok := types.UserIDFromContext(ctx)
	_, key := types.TenantAPIKeyScopeFromContext(ctx)
	if !ok || uid == "" || key || types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb || !types.IsSystemAdminFromContext(ctx) {
		bankFailure(c, bankenrollment.ErrForbidden)
		return "", false
	}
	return uid, true
}
func (h *AuthHandler) BankDepartments(c *gin.Context) {
	uid, ok := h.bankAdmin(c)
	if !ok {
		return
	}
	rows, err := h.bank.Departments(c.Request.Context(), uid)
	if err != nil {
		bankFailure(c, err)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": rows})
}
func (h *AuthHandler) AddBankDepartment(c *gin.Context) {
	uid, ok := h.bankAdmin(c)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name" binding:"required,max=80"`
	}
	if c.ShouldBindJSON(&req) != nil {
		bankFailure(c, bankenrollment.ErrName)
		return
	}
	if err := h.bank.AddDepartment(c.Request.Context(), uid, req.Name); err != nil {
		bankFailure(c, err)
		return
	}
	c.JSON(201, gin.H{"success": true})
}
func (h *AuthHandler) EnableBankDepartment(c *gin.Context) {
	uid, ok := h.bankAdmin(c)
	if !ok {
		return
	}
	var req struct {
		Enabled *bool `json:"enabled" binding:"required"`
	}
	if c.ShouldBindJSON(&req) != nil {
		bankFailure(c, bankenrollment.ErrDepartment)
		return
	}
	if err := h.bank.SetEnabled(c.Request.Context(), uid, c.Param("id"), *req.Enabled); err != nil {
		bankFailure(c, err)
		return
	}
	c.JSON(200, gin.H{"success": true})
}
func (h *AuthHandler) PendingBankEnrollments(c *gin.Context) {
	uid, ok := h.bankAdmin(c)
	if !ok {
		return
	}
	rows, err := h.bank.Pending(c.Request.Context(), uid)
	if err != nil {
		bankFailure(c, err)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": rows})
}
func (h *AuthHandler) DecideBankEnrollment(approve bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, ok := h.bankAdmin(c)
		if !ok {
			return
		}
		if err := h.provisioning(c.Request.Context()).Decide(c.Request.Context(), uid, c.Param("id"), approve); err != nil {
			bankFailure(c, err)
			return
		}
		c.JSON(200, gin.H{"success": true})
	}
}
