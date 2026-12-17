package bankspace

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupRosterDepartmentVisibility(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner, member := f.user("owner", false), f.user("member", false)
	maintainer, outsider := f.user("maintainer", false), f.user("admin", true)
	f.dept("运营管理部", owner)
	f.dept("小微金融部", member)
	g, err := f.svc.CreateGroup(ctx, owner, "业务交接复核组")
	require.NoError(t, err)
	require.NoError(t, f.svc.AddGroupMember(ctx, owner, g.ID, member.UserID, "member"))
	require.NoError(t, f.svc.AddGroupMember(ctx, owner, g.ID, maintainer.UserID, "maintainer"))

	for role, viewer := range map[string]Actor{"owner": owner, "maintainer": maintainer, "member": member} {
		detail, err := f.svc.Group(ctx, viewer, g.ID)
		require.NoError(t, err)
		require.Equal(t, role, detail.MyRole)
		b, err := json.Marshal(detail.Owner)
		require.NoError(t, err)
		require.JSONEq(t, `{"user_id":"`+owner.UserID+`","name":"owner","department_name":"运营管理部"}`, string(b))
		require.ElementsMatch(t, []GroupMember{
			{UserID: member.UserID, Name: "member", DepartmentName: "小微金融部", Role: "member"},
			{UserID: maintainer.UserID, Name: "maintainer", Role: "maintainer"},
		}, detail.Members)
	}
	_, err = f.svc.Group(ctx, outsider, g.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, f.svc.RemoveGroupMember(ctx, owner, g.ID, member.UserID))
	_, err = f.svc.Group(ctx, member, g.ID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestGroupRosterReflectsCurrentAffiliation(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner, member, admin := f.user("owner", false), f.user("member", false), f.user("admin", true)
	next := f.dept("风险管理部", member)
	g, err := f.svc.CreateGroup(ctx, owner, "复核组")
	require.NoError(t, err)
	require.NoError(t, f.svc.AddGroupMember(ctx, owner, g.ID, member.UserID, "member"))
	check := func(ownerDept, memberDept string) {
		t.Helper()
		detail, err := f.svc.Group(ctx, member, g.ID)
		require.NoError(t, err)
		require.Equal(t, owner.UserID, detail.Owner.UserID)
		require.Equal(t, ownerDept, detail.Owner.DepartmentName)
		require.Len(t, detail.Members, 1)
		require.Equal(t, memberDept, detail.Members[0].DepartmentName)
	}
	check("", "风险管理部")
	_, err = f.svc.UpdateMember(ctx, admin, owner.UserID, &next, nil)
	require.NoError(t, err)
	check("风险管理部", "风险管理部")
	on, off := true, false
	_, err = f.svc.UpdateDepartment(ctx, admin, next, nil, &off)
	require.NoError(t, err)
	check("", "")
	_, err = f.svc.UpdateDepartment(ctx, admin, next, nil, &on)
	require.NoError(t, err)
	_, err = f.svc.UpdateMember(ctx, admin, owner.UserID, nil, &off)
	require.NoError(t, err)
	check("", "风险管理部")
	_, err = f.svc.Group(ctx, owner, g.ID)
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.svc.UpdateMember(ctx, admin, owner.UserID, nil, &on)
	require.NoError(t, err)
	check("风险管理部", "风险管理部")
}
