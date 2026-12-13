package bankspace

import (
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGovernanceOptIn(t *testing.T) {
	fixture := newFixture(t)
	ctx, db := t.Context(), fixture.db
	require.NoError(t, db.AutoMigrate(&documentEvent{}, &types.Chunk{}))
	manager := fixture.user("负责人", false)
	reader := fixture.user("阅读人", false)
	department := fixture.dept("运营部", reader)
	id := fixture.kb(manager, "合规文档")
	fixture.grant(id, manager, SubjectDepartment, department, LevelRead, true, false)
	fixture.grant(id, manager, SubjectPlaza, plazaSubjectID, LevelRead, true, false)
	doc := types.Knowledge{TenantID: manager.TenantID, KnowledgeBaseID: id, Title: "文件", Type: "file",
		CreatedAt: fixture.clock.AddDate(0, 0, -14), ParseStatus: types.ParseStatusCompleted,
		CustomMetadata: types.JSON(`{"密级":"内部","last_review":"2026-11-24"}`)}
	require.NoError(t, db.Create(&doc).Error)
	require.NoError(t, db.Table("knowledge_bases").Where("id=?", id).Update("document_policy", 14).Error)
	queries := 0
	require.NoError(t, db.Callback().Row().Before("gorm:row").Register("count_scan", func(tx *gorm.DB) {
		if tx.Statement.Table == "chunks" {
			queries++
		}
	}))
	change := func(config Governance) error {
		_, err := fixture.svc.changePolicy(ctx, manager, id, policyChange{Policy: 14, Expected: 14, Governance: &config})
		return err
	}
	read := func(actor Actor) documentNotice {
		rows, err := fixture.svc.documentNotices(ctx, actor, id, []string{doc.ID}, false)
		require.NoError(t, err)
		return rows[doc.ID]
	}
	config, err := fixture.svc.governanceSettings(ctx, manager, id)
	require.NoError(t, err)
	require.Equal(t, types.DocumentPolicy(14), config["policy"])
	require.Equal(t, Governance{}, config["governance"])
	require.Empty(t, read(manager))
	for _, invalid := range []Governance{{Review: true, ReviewDays: 7}, {Review: true, ReviewOwner: "岗", ReviewDays: 3651}, {Output: true}, {ReviewOwner: strings.Repeat("岗", 65)}} {
		require.ErrorIs(t, change(invalid), ErrInvalid)
	}
	require.NoError(t, change(Governance{Classification: true}))
	require.Equal(t, "内部", *read(reader).Classification)
	require.Nil(t, read(manager).Review)
	overview, err := fixture.svc.Overview(ctx, reader)
	require.NoError(t, err)
	require.True(t, overview.Department.Items[0].Classified)
	require.True(t, overview.Plaza.Items[0].Classified)
	require.NoError(t, change(Governance{Revision: 1, Review: true, ReviewOwner: "运营岗", ReviewDays: 7}))
	require.Nil(t, read(manager).Classification)
	require.Equal(t, &reviewNotice{Owner: "运营岗", Last: "2026-11-24", Next: "2026-12-01"}, read(manager).Review)
	fixture.clock = time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	require.True(t, read(manager).Review.Overdue)
	label := "内部"
	require.ErrorIs(t, fixture.svc.changeMark(ctx, manager, id, doc.ID, markChange{ConfigRevision: 2, Classification: &label}), ErrConflict)
	require.NoError(t, change(Governance{Revision: 2, Output: true, RestrictPrint: true}))
	access, err := fixture.svc.MyAccess(ctx, reader, id)
	require.NoError(t, err)
	require.True(t, access.Watermark)
	require.False(t, access.CanPrint || access.CanDownload || access.ParsedOnly)
	require.Zero(t, queries)
	require.NoError(t, change(Governance{Revision: 3, Sensitive: true}))
	require.Nil(t, read(reader).Sensitive)
	require.Zero(t, queries)
	require.Equal(t, "partial", read(manager).Sensitive.Status)
	require.Positive(t, queries)
	require.NoError(t, change(Governance{Revision: 4}))
	require.Empty(t, read(manager))
	access, err = fixture.svc.MyAccess(ctx, reader, id)
	require.NoError(t, err)
	require.True(t, access.CanPrint && access.Watermark && !access.CanDownload)
	require.NoError(t, db.Table("knowledge_bases").Where("id=?", id).Update("type", "faq").Error)
	require.ErrorIs(t, change(Governance{Revision: 5, Sensitive: true}), ErrInvalid)
	access, err = fixture.svc.MyAccess(ctx, manager, id)
	require.NoError(t, err)
	require.False(t, access.CanGovern)
}

func TestGovernanceAuditRedaction(t *testing.T) {
	question := "请核对 ４１１１　11１１－1111-1111 和 １１０１０５１９４９１２３１００２Ｘ"
	answer := maskAnswer(Answer{Question: question, Citations: []Citation{{Sentence: question}}})
	require.Equal(t, "请核对 〔已脱敏〕 和 〔已脱敏〕", answer.Question)
	require.Equal(t, answer.Question, answer.Citations[0].Sentence)
}

func TestGovernanceConcurrentSave(t *testing.T) {
	fixture := newFixture(t)
	require.NoError(t, fixture.db.AutoMigrate(&documentEvent{}))
	manager := fixture.user("管理人", false)
	id := fixture.kb(manager, "文档库")
	another := fixture.kb(manager, "另一库")
	require.NoError(t, fixture.db.Create(&Governance{KBID: another, TenantID: manager.TenantID, Revision: 1, ReviewDays: 14}).Error)
	for revision := range 2 {
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, config := range []Governance{{Revision: revision, Classification: true}, {Revision: revision, Sensitive: true}} {
			go func() {
				<-start
				_, err := fixture.svc.changePolicy(t.Context(), manager, id, policyChange{Governance: &config})
				results <- err
			}()
		}
		close(start)
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		require.NoError(t, first)
		require.ErrorIs(t, second, ErrConflict)
	}
	rows, err := governanceFor(fixture.db, []string{id, another})
	require.NoError(t, err)
	require.Equal(t, 2, rows[id].Revision)
	require.NotEqual(t, rows[id].Sensitive, rows[id].Classification)
	require.Equal(t, 1, rows[another].Revision)
	require.Equal(t, 14, rows[another].ReviewDays)
	var count int64
	require.NoError(t, fixture.db.Model(&documentEvent{}).Where("kb_id=?", id).Count(&count).Error)
	require.Equal(t, int64(2), count)
}

func TestGovernanceCitationCoverage(t *testing.T) {
	fixture := newFixture(t)
	ctx := t.Context()
	manager := fixture.user("管理员", false)
	fixture.svc.labels = classificationLabels([]string{"普通", "受限", "严控"})
	libs := make(map[string]searchLibrary)
	docs := make(map[string]types.Knowledge)
	var sources []AnswerDocument
	for index, label := range []string{"普通", "受限", "", "严控", "普通"} {
		kb := fixture.kb(manager, "规范")
		libs[kb] = searchLibrary{kbRow: kbRow{ID: kb, TenantID: manager.TenantID}}
		if index < 4 {
			require.NoError(t, fixture.db.Create(&Governance{KBID: kb, TenantID: manager.TenantID, Revision: 1, Classification: true}).Error)
		}
		doc := types.Knowledge{ID: kb, TenantID: manager.TenantID, KnowledgeBaseID: kb,
			CustomMetadata: types.JSON(`{"classification":"` + label + `"}`)}
		docs[doc.ID] = doc
		sources = append(sources, AnswerDocument{ID: doc.ID, KBID: kb})
	}
	for _, scenario := range []struct {
		indices        []int
		label          string
		mixed, missing bool
	}{
		{[]int{0, 1}, "受限", false, false},
		{[]int{0, 1, 4}, "受限", true, false},
		{[]int{1, 2}, "", false, true},
		{[]int{2, 3}, "严控", false, true},
		{[]int{4}, "", false, false},
	} {
		answer := Answer{Documents: sources}
		for _, index := range scenario.indices {
			answer.Citations = append(answer.Citations, Citation{DocumentID: sources[index].ID})
		}
		require.NoError(t, fixture.svc.applyAnswerGovernance(ctx, []*Answer{&answer}, docs, libs))
		require.Equal(t, scenario.label, answer.Classification)
		require.Equal(t, scenario.mixed, answer.Mixed)
		require.Equal(t, scenario.missing, answer.Unclassified)
	}
}
