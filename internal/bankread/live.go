package bankread

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"gorm.io/gorm"
)

type policyAuthority struct{ policy *bankaccess.Service }

func (p policyAuthority) marked(ctx context.Context, scope Scope) (bool, error) {
	return p.policy.IsControlled(ctx, scope.TenantID, scope.LibraryID)
}

func (p policyAuthority) decide(ctx context.Context, scope Scope, active []activeVersion, action operation) ([]decision, error) {
	resources := make([]bankaccess.Resource, 0, len(active))
	for _, v := range active {
		resources = append(resources, bankaccess.Resource{
			TenantID: scope.TenantID, KBID: scope.LibraryID, DocID: v.DocumentID,
			Version: v.Revision, FolderID: v.FolderPath, FolderKnown: v.DocumentID != "", NativeAllowed: scope.NativeAllowed,
		})
	}
	op := bankaccess.Action(action)
	answers, err := p.policy.DecideMany(ctx, resources, op)
	if err != nil || len(answers) != len(resources) {
		return nil, ErrUnavailable
	}
	result := make([]decision, len(answers))
	for i, a := range answers {
		if a.Controlled && (a.Reason == "policy_unavailable" || a.Reason == "policy_missing") {
			return nil, ErrUnavailable
		}
		if a.Controlled && a.Allowed && a.Revision > 0 {
			result[i] = decision{Allowed: true, Policy: a.Revision,
				Receipt: bankaccess.ReceiptItem{Resource: resources[i], Action: op, Decision: a}}
		}
	}
	return result, nil
}

func (p policyAuthority) release(ctx context.Context, ds []decision) error {
	items := make([]bankaccess.ReceiptItem, 0, len(ds))
	for _, d := range ds {
		witness, ok := d.Receipt.(bankaccess.ReceiptItem)
		if !ok || !d.Allowed || d.Policy != witness.Decision.Revision {
			return ErrUnavailable
		}
		items = append(items, witness)
	}
	return p.policy.ReceiptBatch(ctx, items)
}

type livePublication struct{ db *gorm.DB }

func published(v bankpublication.ActiveVersion) activeVersion {
	return activeVersion{DocumentID: v.NativeID, RecordID: v.RecordID, FolderPath: v.FolderPath, Revision: v.Version}
}

func (p livePublication) active(ctx context.Context, s Scope) (map[string]activeVersion, error) {
	rows, err := bankpublication.ActiveVersions(ctx, p.db, s.TenantID, s.LibraryID)
	if err != nil || rows == nil {
		return nil, ErrUnavailable
	}
	result := make(map[string]activeVersion, len(rows))
	for id, row := range rows {
		result[id] = published(row)
	}
	return result, nil
}
func (p livePublication) activeOne(ctx context.Context, s Scope, id string) (activeVersion, bool, error) {
	row, ok, err := bankpublication.ActiveVersionFor(ctx, p.db, s.TenantID, s.LibraryID, id)
	if errors.Is(err, bankpublication.ErrInvalid) {
		return activeVersion{}, false, nil
	}
	return published(row), ok, err
}

func liveReader(db *gorm.DB) Reader {
	return Reader{
		authority: policyAuthority{bankaccess.New(db)},
		store:     nativeStoreFor(db, livePublication{db: db}, bankpublication.NativeChannel),
	}
}
