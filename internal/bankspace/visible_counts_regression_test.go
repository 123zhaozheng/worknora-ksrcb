package bankspace

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestBankRegressionSpaceCounts(t *testing.T) {
	fixture := newFixture(t)
	ctx := t.Context()
	owner := fixture.user("owner", false)
	editor := fixture.user("editor", false)
	reader := fixture.user("reader", false)
	searcher := fixture.user("searcher", false)
	department := fixture.dept("合成结算部", editor, reader)
	base := fixture.kb(owner, "结算制度")
	other := fixture.kb(owner, "结算培训")
	add := func(kb, title string, control types.DocumentControl) {
		t.Helper()
		doc := types.Knowledge{TenantID: owner.TenantID, KnowledgeBaseID: kb, Type: "file",
			Title: title, ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled", DocumentControl: control}
		require.NoError(t, fixture.db.Create(&doc).Error)
	}
	add(base, "结算操作规程", types.DocumentControl{})
	add(base, "结算临时通知", types.DocumentControl{
		DocumentFeatures: types.ManageDates, DocumentState: types.DocApproved, ValidThrough: types.BankDay(fixture.clock),
	})
	add(base, "结算操作规程修订稿", types.DocumentControl{
		DocumentFeatures: types.RequireReview, DocumentState: types.DocReview,
	})
	add(other, "结算培训讲义送审稿", types.DocumentControl{
		DocumentFeatures: types.RequireReview, DocumentState: types.DocReview,
	})
	for _, kb := range []string{base, other} {
		fixture.grant(kb, owner, SubjectPlaza, plazaSubjectID, LevelSearchOnly, true, false)
	}
	fixture.grant(base, owner, SubjectDepartment, department, LevelRead, false, false)
	edit, err := fixture.svc.AddGrant(ctx, owner, base, GrantInput{SubjectType: SubjectUser, SubjectID: editor.UserID, Level: LevelEdit})
	require.NoError(t, err)

	check := func(actor Actor, level Level, count, otherCount int64) {
		t.Helper()
		overview, err := fixture.svc.Overview(ctx, actor)
		require.NoError(t, err)
		require.Equal(t, 2, overview.Plaza.Total)
		require.Len(t, overview.Recent, 2, "one entry per library across spaces")
		page, err := fixture.svc.Libraries(ctx, actor, ListQuery{Space: SpacePlaza})
		require.NoError(t, err)
		require.EqualValues(t, 2, page.Total)
		for _, items := range [][]LibrarySummary{overview.Recent, overview.Plaza.Items, page.Items} {
			require.Len(t, items, 2)
			counts := map[string]int64{}
			for _, item := range items {
				counts[item.KBID] = item.DocumentCount
				if item.KBID == base {
					require.Equal(t, level, item.MyLevel)
				}
			}
			require.Equal(t, map[string]int64{base: count, other: otherCount}, counts)
		}
		if actor == reader || actor == editor {
			require.Equal(t, 1, overview.Department.Total)
			require.Len(t, overview.Department.Items, 1)
			require.Equal(t, base, overview.Department.Items[0].KBID)
			require.Equal(t, count, overview.Department.Items[0].DocumentCount)
		}
	}
	check(owner, LevelManage, 3, 1)
	check(editor, LevelEdit, 3, 0)
	check(reader, LevelRead, 2, 0)
	check(searcher, LevelSearchOnly, 2, 0)
	require.NoError(t, fixture.svc.DeleteGrant(ctx, owner, base, edit.ID))
	check(editor, LevelRead, 2, 0)
	fixture.clock = fixture.clock.AddDate(0, 0, 1)
	check(reader, LevelRead, 1, 0)
	check(searcher, LevelSearchOnly, 1, 0)
	check(owner, LevelManage, 3, 1)
}
