package bankspace

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAdminMemberFiltersBeforePagination(t *testing.T) {
	f := newFixture(t)
	admin := f.user("operator", true)
	staff := make([]Actor, 22)
	for i := range staff {
		staff[i] = f.user(fmt.Sprintf("staff%02d", i), false)
		require.NoError(t, f.db.Table("users").Where("id=?", staff[i].UserID).Update("created_at", f.clock.Add(time.Duration(i)*time.Minute)).Error)
	}
	require.NoError(t, f.db.Table("users").Where("id=?", admin.UserID).Update("created_at", f.clock.Add(time.Hour)).Error)
	branch := f.dept("营业部", staff...)
	ops := f.dept("运营部")
	f.admins(branch, staff[0])
	f.admins(ops, staff[0]) // One person with two appointments, on the last unfiltered page.
	require.NoError(t, f.db.Table("users").Where("id=?", staff[1].UserID).Update("is_active", false).Error)

	router := gin.New()
	f.svc.Register(router.Group("/api/v1"))
	get := func(a Actor, params string, want int) Paged[AdminMember] {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/bank/space/admin/members?"+params, nil)
		ctx := types.WithCaller(req.Context(), types.Caller{TenantID: a.TenantID, UserID: a.UserID, Role: types.TenantRoleContributor})
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: a.UserID})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req.WithContext(types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)))
		require.Equal(t, want, w.Code, params)
		var body struct{ Data Paged[AdminMember] }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body.Data
	}
	all := get(admin, "page=1&page_size=20", 200)
	require.EqualValues(t, 23, all.Total)
	require.Len(t, all.Items, 20)
	for _, m := range all.Items {
		require.False(t, m.IsDepartmentAdmin)
	}
	admins := get(admin, "roles=department&page=1&page_size=20", 200)
	require.EqualValues(t, 1, admins.Total)
	require.Len(t, admins.Items, 1)
	require.Equal(t, staff[0].UserID, admins.Items[0].UserID)
	require.True(t, admins.Items[0].IsDepartmentAdmin)
	people := get(admin, "roles=member&page=2&page_size=20", 200)
	require.EqualValues(t, 21, people.Total)
	require.Len(t, people.Items, 1)
	require.Equal(t, staff[1].UserID, people.Items[0].UserID)
	active := get(admin, "roles=member&status=active&page=2&page_size=20", 200)
	require.EqualValues(t, 20, active.Total)
	require.Empty(t, active.Items)
	inactive := get(admin, "department_id="+branch+"&status=inactive&q=STAFF01%40example&roles=member", 200)
	require.EqualValues(t, 1, inactive.Total)
	require.Equal(t, staff[1].UserID, inactive.Items[0].UserID)
	none := get(admin, "department_id="+ops+"&roles=department", 200)
	require.Zero(t, none.Total, "home department, not admin appointment")
	require.NotNil(t, none.Items)
	require.Empty(t, none.Items)
	require.Zero(t, get(admin, "q=%25&roles=department", 200).Total)
	require.EqualValues(t, 2, get(admin, "roles=system%2Cdepartment", 200).Total)
	f.admins(ops, admin)
	require.EqualValues(t, 2, get(admin, "roles=system%2Cdepartment", 200).Total, "dual-role users are not counted twice")
	require.EqualValues(t, 21, get(admin, "roles=member", 200).Total)
	require.EqualValues(t, 23, get(admin, "roles=member,department,system", 200).Total)
	require.EqualValues(t, 1, get(admin, "roles=department,system&department_id="+branch, 200).Total)
	for _, params := range []string{"roles=unknown", "roles=system,unknown", "status=unknown"} {
		get(admin, params, 400)
	}
	for _, actor := range []Actor{staff[0], staff[2]} {
		get(actor, "roles=department", 403)
	}
}
