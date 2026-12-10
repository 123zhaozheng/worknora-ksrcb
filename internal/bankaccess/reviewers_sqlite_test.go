//go:build cgo

package bankaccess

import (
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestEligibleReviewersListsOnlyLiveReviewAllowances(t *testing.T) {
	s, p := openTrainingStore(t)
	for _, q := range []string{
		"CREATE TABLE users (id VARCHAR(36) PRIMARY KEY, username TEXT, is_active BOOLEAN, deleted_at DATETIME)",
		"INSERT INTO users VALUES ('reader','读者',1,NULL),('admin','admin@example.invalid',1,NULL),('other','运营',1,NULL),('checker','复核员',1,NULL),('away','离岗',1,NULL)",
		"INSERT INTO tenant_members VALUES (42,'checker','contributor','active',NULL),(42,'away','contributor','suspended',NULL)",
	} {
		if err := s.db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	p.Members["checker"] = Member{Active: true, EmployeeID: "e-checker", Department: "training", Groups: []string{"checkers"}, Clearance: Internal}
	p.Members["away"] = Member{Active: true, EmployeeID: "e-away", Department: "training", Groups: []string{"checkers"}, Clearance: Internal}
	lib := p.Libraries["controlled"]
	lib.Rules = append(lib.Rules, policyRule(Review, "group", "checkers", "allow", false), policyRule(Review, "group", "readers", "allow", false))
	p.Libraries["controlled"] = lib
	putTrainingPolicy(t, s.db, 2, p)
	kb := Resource{TenantID: 42, KBID: "controlled", NativeAllowed: true}

	got, err := s.EligibleReviewers(BindInteractiveRequest(authenticated("reader", types.TenantRoleOwner)), kb)
	if err != nil || len(got) != 1 || got[0].UserID != "checker" || got[0].Name != "复核员" || got[0].EmployeeID != "e-checker" {
		t.Fatalf("author sees only the live reviewer, never self or a suspended member: %+v / %v", got, err)
	}
	if _, err := s.EligibleReviewers(BindInteractiveRequest(authenticated("other", types.TenantRoleViewer)), kb); !errors.Is(err, ErrDenied) {
		t.Fatalf("a non-author cannot enumerate reviewers: %v", err)
	}
	if _, err := s.EligibleReviewers(authenticated("reader", types.TenantRoleOwner), kb); !errors.Is(err, ErrDenied) {
		t.Fatalf("delegated callers without an interactive admission are refused: %v", err)
	}
}
