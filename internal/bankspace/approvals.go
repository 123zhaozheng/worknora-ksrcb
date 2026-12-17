package bankspace

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ApproverView struct {
	Kind  string   `json:"kind"`
	Names []string `json:"names"`
}

type TimelineStep struct {
	Label     string     `json:"label"`
	ActorName string     `json:"actor_name,omitempty"`
	At        *time.Time `json:"at,omitempty"`
	State     string     `json:"state"`
}

type RequestKB struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DocumentCount int64  `json:"document_count"`
	OwnerName     string `json:"owner_name"`
}

type RequestTarget struct {
	DepartmentID   string `json:"department_id,omitempty"`
	DepartmentName string `json:"department_name,omitempty"`
	MemberCount    *int64 `json:"member_count,omitempty"`
}

type ShareRequest struct {
	IsAppend      bool            `json:"is_append,omitempty"`
	Documents     []PlazaDocument `json:"documents,omitempty"`
	ID            string          `json:"id"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	KB            RequestKB       `json:"kb"`
	Applicant     Owner           `json:"applicant"`
	Target        RequestTarget   `json:"target"`
	Level         Level           `json:"level"`
	Watermark     bool            `json:"watermark"`
	Reshare       bool            `json:"reshare"`
	Category      string          `json:"category,omitempty"`
	Note          string          `json:"note,omitempty"`
	DecidedLevel  Level           `json:"decided_level,omitempty"`
	Comment       string          `json:"comment,omitempty"`
	Approver      ApproverView    `json:"approver"`
	Escalated     bool            `json:"escalated"`
	CreatedAt     time.Time       `json:"created_at"`
	DecidedAt     *time.Time      `json:"decided_at,omitempty"`
	DecidedByName string          `json:"decided_by_name,omitempty"`
	Timeline      []TimelineStep  `json:"timeline"`
}

type RegistrationDetail struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Status     string         `json:"status"`
	Username   string         `json:"username"`
	Email      string         `json:"email"`
	Applicant  Owner          `json:"applicant"`
	Department Dept           `json:"department"`
	Approver   ApproverView   `json:"approver"`
	Escalated  bool           `json:"escalated"`
	CreatedAt  time.Time      `json:"created_at"`
	DecidedAt  *time.Time     `json:"decided_at,omitempty"`
	Comment    string         `json:"comment,omitempty"`
	Timeline   []TimelineStep `json:"timeline"`
}

type ApprovalItem struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	Title      string    `json:"title"`
	Applicant  Owner     `json:"applicant"`
	TargetName string    `json:"target_name,omitempty"`
	Level      Level     `json:"level,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	Escalated  bool      `json:"escalated"`
}

type ApprovalCounts struct {
	Todo            int `json:"todo"`
	Registration    int `json:"registration"`
	DepartmentShare int `json:"department_share"`
	PlazaPublish    int `json:"plaza_publish"`
}

type ApprovalList struct {
	Counts ApprovalCounts `json:"counts"`
	Items  []ApprovalItem `json:"items"`
}

type ApproveInput struct {
	Comment       string `json:"comment"`
	Level         *Level `json:"level"`
	Watermark     *bool  `json:"watermark"`
	AllowDownload *bool  `json:"allow_download"`
}

// route is the computed approver of one pending or decided item.
type route struct {
	kind  string
	dept  string
	names []string
}

func activeAdminNames(db *gorm.DB, dept string) ([]string, error) {
	names := []string{}
	err := db.Table("bank_department_admins a").Joins("JOIN users u ON u.id=a.user_id").
		Where("a.department_id=? AND u.is_active=? AND u.deleted_at IS NULL", dept, true).
		Order("u.username").Pluck("u.username", &names).Error
	return names, err
}

func systemAdminNames(db *gorm.DB) ([]string, error) {
	names := []string{}
	err := db.Table("users").Where("is_system_admin=? AND is_active=? AND deleted_at IS NULL", true, true).
		Order("username").Pluck("username", &names).Error
	return names, err
}

type router struct {
	db       *gorm.DB
	settings Settings
	admins   map[string][]string
	system   []string
	loaded   bool
}

func (r *router) systemNames() ([]string, error) {
	if !r.loaded {
		names, err := systemAdminNames(r.db)
		if err != nil {
			return nil, err
		}
		r.system, r.loaded = names, true
	}
	return r.system, nil
}

func (r *router) deptAdmins(dept string) ([]string, error) {
	if r.admins == nil {
		r.admins = map[string][]string{}
	}
	if names, ok := r.admins[dept]; ok {
		return names, nil
	}
	names, err := activeAdminNames(r.db, dept)
	if err != nil {
		return nil, err
	}
	r.admins[dept] = names
	return names, nil
}

// forShare routes a share request: department admins of the target
// department when it has any, otherwise system administrators (§1.4).
func (r *router) forShare(kind string, dept *string) (route, error) {
	if kind == KindDepartmentShare && dept != nil {
		names, err := r.deptAdmins(*dept)
		if err != nil {
			return route{}, err
		}
		if len(names) > 0 {
			return route{kind: ApproverDepartmentAdmin, dept: *dept, names: names}, nil
		}
	}
	names, err := r.systemNames()
	d := ""
	if dept != nil {
		d = *dept
	}
	return route{kind: ApproverSystemAdmin, dept: d, names: names}, err
}

// forRegistration routes a registration by approver_rule (§1.4).
func (r *router) forRegistration(dept string) (route, error) {
	if r.settings.ApproverRule == "department_first" {
		names, err := r.deptAdmins(dept)
		if err != nil {
			return route{}, err
		}
		if len(names) > 0 {
			return route{kind: ApproverDepartmentAdmin, dept: dept, names: names}, nil
		}
	}
	names, err := r.systemNames()
	return route{kind: ApproverSystemAdmin, dept: dept, names: names}, err
}

// escalated is computed at read time: still waiting for a department admin
// more than escalate_after_days natural days after submission.
func (s *Service) escalated(settings Settings, rt route, status string, created time.Time) bool {
	return status == StatusPending && rt.kind == ApproverDepartmentAdmin && settings.EscalateAfterDays > 0 &&
		calendarDays(created, s.now()) >= settings.EscalateAfterDays
}

// routedTo reports whether the item belongs in v's "todo" box.
func routedTo(v *viewer, rt route, escalated bool) bool {
	if rt.kind == ApproverDepartmentAdmin && v.administers(rt.dept) {
		return true
	}
	return v.SystemAdmin && (rt.kind == ApproverSystemAdmin || escalated)
}

// mayDecide: the routed department admins, or a system administrator.
func mayDecide(v *viewer, kind string, rt route) bool {
	if v.SystemAdmin {
		return true
	}
	return kind != KindPlazaPublish && rt.kind == ApproverDepartmentAdmin && v.administers(rt.dept)
}

func (s *Service) shareRequestView(db *gorm.DB, settings Settings, row requestRow) (*ShareRequest, error) {
	rt, err := (&router{db: db, settings: settings}).forShare(row.Kind, row.DepartmentID)
	if err != nil {
		return nil, err
	}
	return s.shareView(db, settings, row, rt)
}

func (s *Service) shareView(db *gorm.DB, settings Settings, row requestRow, rt route) (*ShareRequest, error) {
	ids := []string{row.ApplicantUserID}
	if row.DecidedBy != nil {
		ids = append(ids, *row.DecidedBy)
	}
	people, err := userNames(db, ids)
	if err != nil {
		return nil, err
	}
	out := &ShareRequest{ID: row.ID, Kind: row.Kind, Status: row.Status, Applicant: people[row.ApplicantUserID],
		Level: row.Level, Watermark: row.Watermark, Reshare: row.Reshare, Approver: ApproverView{Kind: rt.kind, Names: rt.names},
		Escalated: s.escalated(settings, rt, row.Status, row.CreatedAt), CreatedAt: row.CreatedAt, DecidedAt: row.DecidedAt}
	if out.Approver.Names == nil {
		out.Approver.Names = []string{}
	}
	if out.Applicant.UserID == "" {
		out.Applicant = Owner{UserID: row.ApplicantUserID, Name: "—"}
	}
	if row.Category != nil {
		out.Category = *row.Category
	}
	if row.Note != nil {
		out.Note = *row.Note
	}
	if row.Comment != nil {
		out.Comment = *row.Comment
	}
	if row.DecidedLevel != nil {
		out.DecidedLevel = Level(*row.DecidedLevel)
	}
	if row.DecidedBy != nil {
		out.DecidedByName = people[*row.DecidedBy].Name
	}
	var kb struct {
		ID       string
		Name     string
		TenantID uint64
	}
	if err := db.Table("knowledge_bases").Select("id, name, tenant_id").Where("id=?", row.KBID).Limit(1).Scan(&kb).Error; err != nil {
		return nil, err
	}
	out.KB = RequestKB{ID: row.KBID, Name: kb.Name}
	if row.Kind == KindPlazaPublish {
		out.IsAppend = row.PlazaGrantID != nil
		out.Documents, err = batchItems(db, row.ID)
		if err != nil {
			return nil, err
		}
		out.KB.DocumentCount = int64(len(out.Documents))
	} else if counts, err := documentCounts(db, []string{row.KBID}, nil, types.BankDay(s.now()), plazaFilter{}); err == nil {
		out.KB.DocumentCount = counts[row.KBID]
	}
	if kb.TenantID != 0 {
		var owner string
		_ = db.Table("users").Select("username").Where("tenant_id=? AND deleted_at IS NULL", kb.TenantID).Order("created_at").Limit(1).Row().Scan(&owner)
		if owner == "" {
			_ = db.Table("bank_departments").Select("name").Where("tenant_id=?", kb.TenantID).Limit(1).Row().Scan(&owner)
		}
		out.KB.OwnerName = owner
	}
	if row.DepartmentID != nil {
		out.Target.DepartmentID = *row.DepartmentID
		_ = db.Table("bank_departments").Select("name").Where("id=?", *row.DepartmentID).Row().Scan(&out.Target.DepartmentName)
		n, err := departmentMemberCount(db, *row.DepartmentID)
		if err != nil {
			return nil, err
		}
		out.Target.MemberCount = &n
	}
	stage := "部门管理员审批"
	if rt.kind == ApproverSystemAdmin {
		stage = "系统管理员审批"
	}
	done := "共享到部门生效"
	if row.Kind == KindPlazaPublish {
		done = "发布到共享广场"
	}
	out.Timeline = timeline(out.Applicant.Name, row.CreatedAt, stage, done, row.Status, out.DecidedByName, row.DecidedAt, out.Escalated)
	return out, nil
}

func timeline(applicant string, created time.Time, stage, done, status, decider string, decided *time.Time, escalated bool) []TimelineStep {
	at := created
	steps := []TimelineStep{{Label: "提交申请", ActorName: applicant, At: &at, State: "done"}}
	switch status {
	case StatusPending:
		steps = append(steps, TimelineStep{Label: stage, State: "current"})
		if escalated {
			steps = append(steps, TimelineStep{Label: "超时转交系统管理员", State: "current"})
		}
		steps = append(steps, TimelineStep{Label: done, State: "waiting"})
	case StatusApproved:
		steps = append(steps, TimelineStep{Label: stage, ActorName: decider, At: decided, State: "done"},
			TimelineStep{Label: done, At: decided, State: "done"})
	case StatusRejected:
		steps = append(steps, TimelineStep{Label: stage + "（已驳回）", ActorName: decider, At: decided, State: "rejected"},
			TimelineStep{Label: done, State: "waiting"})
	case StatusWithdrawn:
		steps = append(steps, TimelineStep{Label: "申请人已撤回", ActorName: applicant, At: decided, State: "rejected"},
			TimelineStep{Label: done, State: "waiting"})
	}
	return steps
}

type enrollmentRow struct {
	ID             string
	Status         string
	Username       string
	Email          string
	DepartmentID   string
	DepartmentName string
	CreatedAt      time.Time
	DecidedAt      *time.Time
	DecidedBy      *string
	Comment        *string
}

func enrollments(db *gorm.DB) *gorm.DB {
	return db.Table("bank_enrollments e").Joins("JOIN bank_departments d ON d.id=e.department_id").
		Select("e.id, e.status, e.username, e.email, e.department_id, d.name AS department_name, e.created_at, e.decided_at, e.decided_by, e.comment")
}

func (s *Service) registrationView(db *gorm.DB, settings Settings, row enrollmentRow, rt route) (*RegistrationDetail, error) {
	out := &RegistrationDetail{ID: row.ID, Kind: KindRegistration, Status: row.Status, Username: row.Username, Email: row.Email,
		Applicant:  Owner{Name: row.Username, DepartmentName: row.DepartmentName},
		Department: Dept{ID: row.DepartmentID, Name: row.DepartmentName}, Approver: ApproverView{Kind: rt.kind, Names: rt.names},
		Escalated: s.escalated(settings, rt, row.Status, row.CreatedAt), CreatedAt: row.CreatedAt, DecidedAt: row.DecidedAt}
	if out.Approver.Names == nil {
		out.Approver.Names = []string{}
	}
	if row.Comment != nil {
		out.Comment = *row.Comment
	}
	decider := ""
	if row.DecidedBy != nil {
		people, err := userNames(db, []string{*row.DecidedBy})
		if err != nil {
			return nil, err
		}
		decider = people[*row.DecidedBy].Name
	}
	stage := "部门管理员审批"
	if rt.kind == ApproverSystemAdmin {
		stage = "系统管理员审批"
	}
	out.Timeline = timeline(row.Username, row.CreatedAt, stage, "开通账号", row.Status, decider, row.DecidedAt, out.Escalated)
	out.Timeline[0].Label = "提交注册"
	return out, nil
}

func titleFor(kind, kb, target, username string) string {
	switch kind {
	case KindRegistration:
		return "注册申请：" + username
	case KindDepartmentShare:
		return "共享「" + kb + "」到" + target
	default:
		return "发布「" + kb + "」到共享广场"
	}
}

// Approvals answers GET /approvals.
func (s *Service) Approvals(ctx context.Context, actor Actor, box, kind, q string) (*ApprovalList, error) {
	switch box {
	case "", "todo":
		box = "todo"
	case "mine", "done":
	default:
		return nil, invalid("box 必须为 todo、mine 或 done")
	}
	switch kind {
	case "", KindRegistration, KindDepartmentShare, KindPlazaPublish:
	default:
		return nil, invalid("无效的审批类型")
	}
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	settings, err := loadSettings(db)
	if err != nil {
		return nil, err
	}
	rt := &router{db: db, settings: settings}
	todo, err := s.todo(db, v, rt)
	if err != nil {
		return nil, err
	}
	out := &ApprovalList{Items: []ApprovalItem{}}
	for _, it := range todo {
		out.Counts.Todo++
		switch it.Kind {
		case KindRegistration:
			out.Counts.Registration++
		case KindDepartmentShare:
			out.Counts.DepartmentShare++
		case KindPlazaPublish:
			out.Counts.PlazaPublish++
		}
	}
	items := todo
	if box != "todo" {
		if items, err = s.history(db, v, rt, box); err != nil {
			return nil, err
		}
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	for _, it := range items {
		if kind != "" && it.Kind != kind {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(it.Title+"\n"+it.Applicant.Name+"\n"+it.TargetName), needle) {
			continue
		}
		out.Items = append(out.Items, it)
	}
	sort.SliceStable(out.Items, func(i, j int) bool { return out.Items[i].CreatedAt.After(out.Items[j].CreatedAt) })
	if len(out.Items) > 200 {
		out.Items = out.Items[:200]
	}
	return out, nil
}

// PendingCount is Me.pending_approvals.
func (s *Service) pendingCount(db *gorm.DB, v *viewer) (int, error) {
	settings, err := loadSettings(db)
	if err != nil {
		return 0, err
	}
	items, err := s.todo(db, v, &router{db: db, settings: settings})
	return len(items), err
}

type shareListRow struct {
	requestRow
	KBName         string
	DepartmentName *string
}

func shareRequests(db *gorm.DB) *gorm.DB { return db.Model(&requestRow{}) }

// withNames attaches library and department names to request rows.
func withNames(db *gorm.DB, rows []requestRow) ([]shareListRow, error) {
	kbs, depts := []string{}, []string{}
	for _, r := range rows {
		kbs = append(kbs, r.KBID)
		if r.DepartmentID != nil {
			depts = append(depts, *r.DepartmentID)
		}
	}
	names := map[string]string{}
	if len(kbs) > 0 {
		var x []struct{ ID, Name string }
		if err := db.Table("knowledge_bases").Where("id IN ?", kbs).Select("id, name").Scan(&x).Error; err != nil {
			return nil, err
		}
		for _, k := range x {
			names[k.ID] = k.Name
		}
	}
	deptNames := map[string]string{}
	if len(depts) > 0 {
		var x []struct{ ID, Name string }
		if err := db.Table("bank_departments").Where("id IN ?", depts).Select("id, name").Scan(&x).Error; err != nil {
			return nil, err
		}
		for _, d := range x {
			deptNames[d.ID] = d.Name
		}
	}
	out := make([]shareListRow, 0, len(rows))
	for _, r := range rows {
		x := shareListRow{requestRow: r, KBName: names[r.KBID]}
		if r.DepartmentID != nil {
			n := deptNames[*r.DepartmentID]
			x.DepartmentName = &n
		}
		out = append(out, x)
	}
	return out, nil
}

func (s *Service) shareItem(rt *router, people map[string]Owner, row shareListRow) (ApprovalItem, route, error) {
	r, err := rt.forShare(row.Kind, row.DepartmentID)
	if err != nil {
		return ApprovalItem{}, r, err
	}
	target := "共享知识广场"
	if row.DepartmentName != nil {
		target = *row.DepartmentName
	}
	applicant := people[row.ApplicantUserID]
	if applicant.Name == "" {
		applicant = Owner{UserID: row.ApplicantUserID, Name: "—"}
	}
	level := row.Level
	if row.DecidedLevel != nil {
		level = Level(*row.DecidedLevel)
	}
	return ApprovalItem{ID: row.ID, Kind: row.Kind, Status: row.Status, Title: titleFor(row.Kind, row.KBName, target, ""),
		Applicant: applicant, TargetName: target, Level: level, CreatedAt: row.CreatedAt,
		Escalated: s.escalated(rt.settings, r, row.Status, row.CreatedAt)}, r, nil
}

func (s *Service) shareItems(db *gorm.DB, rt *router, q *gorm.DB) ([]ApprovalItem, []route, error) {
	var raw []requestRow
	if err := q.Order("created_at DESC").Limit(500).Find(&raw).Error; err != nil {
		return nil, nil, err
	}
	rows, err := withNames(db, raw)
	if err != nil {
		return nil, nil, err
	}
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.ApplicantUserID)
	}
	people, err := userNames(db, ids)
	if err != nil {
		return nil, nil, err
	}
	items := make([]ApprovalItem, 0, len(rows))
	routes := make([]route, 0, len(rows))
	for _, r := range rows {
		it, rr, err := s.shareItem(rt, people, r)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, it)
		routes = append(routes, rr)
	}
	return items, routes, nil
}

func (s *Service) registrationItems(rt *router, q *gorm.DB) ([]ApprovalItem, []route, error) {
	var rows []enrollmentRow
	if err := q.Order("e.created_at DESC").Limit(500).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	items := make([]ApprovalItem, 0, len(rows))
	routes := make([]route, 0, len(rows))
	for _, r := range rows {
		rr, err := rt.forRegistration(r.DepartmentID)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, ApprovalItem{ID: r.ID, Kind: KindRegistration, Status: r.Status, Title: titleFor(KindRegistration, "", "", r.Username),
			Applicant: Owner{Name: r.Username, DepartmentName: r.DepartmentName}, TargetName: r.DepartmentName, CreatedAt: r.CreatedAt,
			Escalated: s.escalated(rt.settings, rr, r.Status, r.CreatedAt)})
		routes = append(routes, rr)
	}
	return items, routes, nil
}

func (s *Service) todo(db *gorm.DB, v *viewer, rt *router) ([]ApprovalItem, error) {
	if !v.SystemAdmin && len(v.Admin) == 0 {
		return []ApprovalItem{}, nil
	}
	out := []ApprovalItem{}
	regs, rr, err := s.registrationItems(rt, enrollments(db).Where("e.status=?", StatusPending))
	if err != nil {
		return nil, err
	}
	for i, it := range regs {
		if routedTo(v, rr[i], it.Escalated) {
			out = append(out, it)
		}
	}
	shares, sr, err := s.shareItems(db, rt, shareRequests(db).Where("status=?", StatusPending))
	if err != nil {
		return nil, err
	}
	for i, it := range shares {
		if routedTo(v, sr[i], it.Escalated) {
			out = append(out, it)
		}
	}
	return out, nil
}

func (s *Service) history(db *gorm.DB, v *viewer, rt *router, box string) ([]ApprovalItem, error) {
	if box == "mine" {
		items, _, err := s.shareItems(db, rt, shareRequests(db).Where("applicant_user_id=?", v.ID))
		return items, err
	}
	regs, _, err := s.registrationItems(rt, enrollments(db).Where("e.decided_by=? AND e.status<>?", v.ID, StatusPending))
	if err != nil {
		return nil, err
	}
	shares, _, err := s.shareItems(db, rt, shareRequests(db).Where("decided_by=? AND status IN ?", v.ID, []string{StatusApproved, StatusRejected}))
	if err != nil {
		return nil, err
	}
	return append(regs, shares...), nil
}

// Approval answers GET /approvals/:kind/:id.
func (s *Service) Approval(ctx context.Context, actor Actor, kind, id string) (any, error) {
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.approvalDetail(db, v, kind, id)
}

func (s *Service) approvalDetail(db *gorm.DB, v *viewer, kind, id string) (any, error) {
	settings, err := loadSettings(db)
	if err != nil {
		return nil, err
	}
	rt := &router{db: db, settings: settings}
	switch kind {
	case KindRegistration:
		var row enrollmentRow
		r := enrollments(db).Where("e.id=?", id).Limit(1).Scan(&row)
		if r.Error != nil {
			return nil, r.Error
		}
		if r.RowsAffected != 1 {
			return nil, ErrNotFound
		}
		rr, err := rt.forRegistration(row.DepartmentID)
		if err != nil {
			return nil, err
		}
		if !mayDecide(v, kind, rr) && !(row.DecidedBy != nil && *row.DecidedBy == v.ID) {
			return nil, ErrNotFound
		}
		return s.registrationView(db, settings, row, rr)
	case KindDepartmentShare, KindPlazaPublish:
		var row requestRow
		r := db.Where("id=? AND kind=?", id, kind).Limit(1).Find(&row)
		if r.Error != nil {
			return nil, r.Error
		}
		if r.RowsAffected != 1 {
			return nil, ErrNotFound
		}
		rr, err := rt.forShare(row.Kind, row.DepartmentID)
		if err != nil {
			return nil, err
		}
		if row.ApplicantUserID != v.ID && !mayDecide(v, kind, rr) && !(row.DecidedBy != nil && *row.DecidedBy == v.ID) {
			return nil, ErrNotFound
		}
		return s.shareView(db, settings, row, rr)
	}
	return nil, ErrNotFound
}

// Decide answers POST /approvals/:kind/:id/(approve|reject).
func (s *Service) Decide(ctx context.Context, actor Actor, kind, id string, approve bool, in ApproveInput) (any, error) {
	in.Comment = strings.TrimSpace(in.Comment)
	if !approve && in.Comment == "" {
		return nil, invalid("驳回时必须填写意见")
	}
	if len([]rune(in.Comment)) > 500 {
		return nil, invalid("意见不超过 500 字")
	}
	switch kind {
	case KindRegistration:
		if err := s.decideRegistration(ctx, actor, id, approve, in.Comment); err != nil {
			return nil, err
		}
	case KindDepartmentShare, KindPlazaPublish:
		if err := s.decideShare(ctx, actor, kind, id, approve, in); err != nil {
			return nil, err
		}
	default:
		return nil, ErrNotFound
	}
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.approvalDetail(db, v, kind, id)
}

func (s *Service) decideRegistration(ctx context.Context, actor Actor, id string, approve bool, comment string) error {
	if s.enrollment == nil {
		return ErrUnavailable
	}
	store := s.enrollment(ctx)
	if store == nil {
		return ErrUnavailable
	}
	err := store.Decide(ctx, actor.UserID, id, approve, comment, func(tx *gorm.DB, dept string) error {
		v, err := loadViewer(tx, actor.UserID)
		if err != nil {
			return err
		}
		settings, err := loadSettings(tx)
		if err != nil {
			return err
		}
		rr, err := (&router{db: tx, settings: settings}).forRegistration(dept)
		if err != nil {
			return err
		}
		if !mayDecide(v, KindRegistration, rr) {
			return forbidden("无权审批该注册申请")
		}
		return nil
	})
	switch {
	case errors.Is(err, bankenrollment.ErrApplication):
		var n int64
		if e := s.db.WithContext(ctx).Table("bank_enrollments").Where("id=?", id).Count(&n).Error; e == nil && n == 0 {
			return ErrNotFound
		}
		return conflict(err.Error())
	case errors.Is(err, bankenrollment.ErrDepartment):
		return invalid(err.Error())
	case errors.Is(err, bankenrollment.ErrDuplicate):
		return conflict(err.Error())
	}
	return err
}

func (s *Service) decideShare(ctx context.Context, actor Actor, kind, id string, approve bool, in ApproveInput) error {
	return s.tx(ctx, func(tx *gorm.DB) error {
		v, err := loadViewer(tx, actor.UserID)
		if err != nil {
			return err
		}
		var row requestRow
		r := tx.Where("id=? AND kind=?", id, kind).Limit(1).Find(&row)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrNotFound
		}
		if row.Status != StatusPending {
			return conflict("申请状态已变化，请刷新")
		}
		settings, err := loadSettings(tx)
		if err != nil {
			return err
		}
		rr, err := (&router{db: tx, settings: settings}).forShare(row.Kind, row.DepartmentID)
		if err != nil {
			return err
		}
		if !mayDecide(v, kind, rr) {
			return forbidden("无权审批该申请")
		}
		if row.ApplicantUserID == v.ID && !v.SystemAdmin {
			return forbidden("不能审批自己提交的申请")
		}
		now := s.now().UTC()
		updates := map[string]any{"decided_at": now, "decided_by": v.ID, "comment": optional(in.Comment)}
		if !approve {
			updates["status"] = StatusRejected
		} else {
			level, watermark := row.Level, row.Watermark
			if in.Level != nil {
				if !in.Level.Grantable() || in.Level.rank() > row.Level.rank() {
					return invalid("审批时只能降低申请的级别")
				}
				level = *in.Level
			}
			if in.Watermark != nil && *in.Watermark {
				watermark = true
			}
			if in.AllowDownload != nil && !*in.AllowDownload && level.AtLeast(LevelDownload) {
				level = LevelRead
			}
			subject, subjectID := SubjectPlaza, plazaSubjectID
			if kind == KindPlazaPublish {
				level = minLevel(level, settings.PlazaMaxLevel)
				if settings.PlazaWatermark {
					watermark = true
				}
			} else {
				if row.DepartmentID == nil {
					return invalid("申请缺少目标部门")
				}
				subject, subjectID = SubjectDepartment, *row.DepartmentID
			}
			kb, err := loadKB(tx, row.KBID)
			if errors.Is(err, ErrNotFound) {
				return conflict("知识库已删除")
			}
			if err != nil {
				return err
			}
			var g grantRow
			found := tx.Where("kb_id=? AND subject_type=? AND subject_id=?", kb.ID, subject, subjectID).Limit(1).Find(&g)
			if found.Error != nil {
				return found.Error
			}
			if found.RowsAffected == 0 {
				g.ID = uuid.NewString()
			}
			if kind == KindPlazaPublish {
				if row.PlazaGrantID != nil && (found.RowsAffected == 0 || *row.PlazaGrantID != g.ID) {
					return conflict("该知识库已下架，请退回后重新提交")
				}
				if found.RowsAffected == 1 && (level != minLevel(g.Level, settings.PlazaMaxLevel) || watermark != (g.Watermark || settings.PlazaWatermark)) {
					return conflict("追加批次须沿用广场现有权限，请先调整知识库授权或退回申请")
				}
				if err := s.approvePlazaBatch(tx, kb, row, g.ID); err != nil {
					return err
				}
			}
			if found.RowsAffected == 1 && kind != KindPlazaPublish {
				if err := tx.Model(&grantRow{}).Where("id=?", g.ID).Updates(map[string]any{"level": level, "watermark": watermark,
					"reshare": row.Reshare, "category": row.Category}).Error; err != nil {
					return err
				}
			} else if found.RowsAffected == 0 {
				if err := tx.Create(&grantRow{ID: g.ID, KBID: kb.ID, OwnerTenantID: kb.TenantID, SubjectType: subject,
					SubjectID: subjectID, Level: level, Watermark: watermark, Reshare: row.Reshare, Category: row.Category,
					CreatedBy: row.ApplicantUserID, CreatedAt: now}).Error; err != nil {
					return err
				}
			}
			updates["status"] = StatusApproved
			updates["decided_level"] = string(level)
		}
		x := tx.Model(&requestRow{}).Where("id=? AND status=?", id, StatusPending).Updates(updates)
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return conflict("申请状态已变化，请刷新")
		}
		return nil
	})
}
