package access

import (
	"context"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
)

// RequireOrdinaryKBCopy is a subtractive check on already resolved native
// identities. Source and destination must both belong to the exact trusted
// tenant. For an authorized create, the destination is the native reserved ID;
// a retry checks that same ID again before touching existing content.
func RequireOrdinaryKBCopy(ctx context.Context, tenant uint64, src, dst string) error {
	if tenant == 0 || src == "" || dst == "" {
		return apperrors.NewNotFoundError("knowledge base not found")
	}
	for _, id := range []string{src, dst} {
		control, err := IsControlledKnowledgeBase(ctx, tenant, id)
		if err != nil {
			return apperrors.NewServiceUnavailableError("cannot verify ordinary copy scope")
		}
		if control {
			return apperrors.NewNotFoundError("knowledge base not found")
		}
	}
	return nil
}
