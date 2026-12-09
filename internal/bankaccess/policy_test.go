package bankaccess

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

func policyRule(action Action, kind, id, effect string, cross bool) Rule {
	return Rule{Action: action, Subject: Subject{Kind: kind, ID: id}, Effect: effect, CrossDepartment: cross}
}

func trainingPolicy() Policy {
	return Policy{
		Members: map[string]Member{
			"reader": {Active: true, EmployeeID: "e-reader", Department: "training", Groups: []string{"readers"}, Clearance: Internal},
			"other":  {Active: true, EmployeeID: "e-other", Department: "ops", Positions: []string{"support"}, Clearance: Confidential},
			"admin":  {Active: true, EmployeeID: "e-admin", Department: "training", Clearance: Confidential, PolicyAdmin: true},
		},
		Libraries: map[string]LibraryPolicy{
			"controlled": {
				Department: "training",
				Scope: Scope{Classification: Internal, Rules: []Rule{
					policyRule(Catalog, "group", "readers", "allow", false),
					policyRule(ReadDerived, "group", "readers", "allow", false),
					policyRule(ReadDerived, "position", "support", "allow", true),
					policyRule(Search, "position", "support", "allow", false),
					policyRule(Author, "group", "readers", "allow", false),
				}},
				Folders: map[string]Scope{"restricted": {Classification: Sensitive}},
				Documents: map[string]DocumentPolicy{
					"doc-b": {Scope: Scope{Rules: []Rule{policyRule(ReadDerived, "employee", "e-reader", "deny", false)}}},
					"doc-c": {Versions: map[int64]Scope{2: {Rules: []Rule{policyRule(ReadDerived, "group", "readers", "deny", false)}}}},
					"doc-d": {Scope: Scope{Rules: []Rule{policyRule(Download, "group", "readers", "allow", false)}}},
				},
			},
		},
	}
}

func TestSubtractivePolicy(t *testing.T) {
	p := trainingPolicy()
	person := Actor{TenantID: 42, UserID: "reader", Role: types.TenantRoleViewer}
	other := Actor{TenantID: 42, UserID: "other", Role: types.TenantRoleViewer}
	admin := Actor{TenantID: 42, UserID: "admin", Role: types.TenantRoleOwner}
	normal := Resource{TenantID: 42, KBID: "controlled", DocID: "doc-a", Version: 1, NativeAllowed: true, FolderKnown: true}
	cases := []struct {
		name   string
		actor  Actor
		action Action
		change func(*Resource)
		want   string
	}{
		{"native remains upper bound", person, ReadDerived, func(r *Resource) { r.NativeAllowed = false }, "native_denied"},
		{"reader group positive", person, ReadDerived, nil, "allowed"},
		{"single doc explicit deny", person, ReadDerived, func(r *Resource) { r.DocID = "doc-b" }, "explicit_deny"},
		{"exact published version allowed", person, ReadDerived, func(r *Resource) { r.DocID = "doc-c" }, "allowed"},
		{"exact newer version denied", person, ReadDerived, func(r *Resource) { r.DocID, r.Version = "doc-c", 2 }, "explicit_deny"},
		{"unproven publication denied", person, ReadDerived, func(r *Resource) { r.Version = 0 }, "invalid_scope"},
		{"descendant inherits classification", person, ReadDerived, func(r *Resource) { r.FolderID = "restricted/training" }, "clearance"},
		{"missing native folder denied", person, ReadDerived, func(r *Resource) { r.FolderKnown = false }, "folder_unknown"},
		{"document allow cannot widen KB", person, Download, func(r *Resource) { r.DocID = "doc-d" }, "not_granted"},
		{"explicit cross department", other, ReadDerived, nil, "allowed"},
		{"deny generic cross department", other, Search, nil, "not_granted"},
		{"admin does not imply read", admin, ReadDerived, nil, "not_granted"},
		{"missing library policy denied", person, ReadDerived, func(r *Resource) { r.KBID = "unconfigured" }, "policy_missing"},
		{"foreign tenant denied", person, ReadDerived, func(r *Resource) { r.TenantID = 43 }, "actor_denied"},
		{"viewer cannot author even with bank rule", person, Author, func(r *Resource) { r.DocID, r.Version, r.FolderKnown = "", 0, false }, "actor_denied"},
	}
	for _, v := range cases {
		t.Run(v.name, func(t *testing.T) {
			r := normal
			if v.change != nil {
				v.change(&r)
			}
			if got := evaluate(p, v.actor, r, v.action); got != v.want {
				t.Fatalf("actual %q, want %q", got, v.want)
			}
		})
	}
	p.Space.Classification = Confidential
	if got := evaluate(p, person, normal, ReadDerived); got != "clearance" {
		t.Fatalf("library classification cannot downgrade workspace: %s", got)
	}
}

func authenticated(user string, role types.TenantRole) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 42, UserID: user, Role: role})
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: user})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func TestNativeBindingDoesNotSurviveDetach(t *testing.T) {
	ctx := authenticated("reader", types.TenantRoleViewer)
	if _, ok := ActorFromContext(ctx); ok {
		t.Fatal("raw legacy identity was enough")
	}
	ctx = BindInteractiveRequest(ctx)
	person, ok := ActorFromContext(ctx)
	if !ok || person.TenantID != 42 || person.UserID != "reader" {
		t.Fatal(person, ok)
	}
	cloned := logger.CloneContext(ctx)
	if c := types.CallerFromContext(cloned); c.UserID != person.UserID || c.TenantID != person.TenantID {
		t.Fatal("native identity should remain available", c)
	}
	for _, x := range []context.Context{
		cloned,
		BindInteractiveRequest(WithoutHumanAccess(ctx)),
		BindInteractiveRequest(types.WithPrincipal(ctx, types.MCPEndpointPrincipal(42, "machine"))),
		BindInteractiveRequest(types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "reader", ActingVia: "automation:fictional"})),
	} {
		if _, ok := ActorFromContext(x); ok {
			t.Fatal("delegation acquired in-person permissions")
		}
	}
}

func TestPolicyDecodeRejectsAmbiguousAndUnknownFields(t *testing.T) {
	raw, err := json.Marshal(trainingPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if p, err := decodePolicy(string(raw)); err != nil || len(p.Libraries) != 1 {
		t.Fatal(err)
	}
	for _, ambiguous := range []string{
		`{"members":{},"Members":{},"libraries":{}}`,
		`{"members":{},"libraries":{},"extend_admin":true}`,
		`{"members":null,"libraries":{}}`,
		string(raw) + `{}`,
	} {
		if _, err := decodePolicy(ambiguous); err == nil {
			t.Fatal("malformed or unknown field accepted")
		}
	}
}
