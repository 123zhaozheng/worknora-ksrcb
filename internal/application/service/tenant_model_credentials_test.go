package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type modelCredentialTenants struct {
	interfaces.TenantRepository
	owner *types.Tenant
	calls []uint64
}

func (r *modelCredentialTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	r.calls = append(r.calls, id)
	return r.owner, nil
}
