package bankaccess

import (
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

const MaxPolicyBytes = 512 << 10
const MaxLibraries = 400

type Level string

const (
	Public       Level = "public"
	Internal     Level = "internal"
	Sensitive    Level = "sensitive"
	Confidential Level = "confidential"
)

func (l Level) rank() int {
	return slices.Index([]Level{Public, Internal, Sensitive, Confidential}, l) + 1
}

type Subject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type Rule struct {
	Action          Action  `json:"action"`
	Subject         Subject `json:"subject"`
	Effect          string  `json:"effect"`
	CrossDepartment bool    `json:"cross_department,omitempty"`
}

type Scope struct {
	Classification Level  `json:"classification,omitempty"`
	Rules          []Rule `json:"rules,omitempty"`
}

type DocumentPolicy struct {
	Scope
	Versions map[int64]Scope `json:"versions,omitempty"`
}

type LibraryPolicy struct {
	Scope
	Department string                    `json:"department"`
	Folders    map[string]Scope          `json:"folders,omitempty"`
	Documents  map[string]DocumentPolicy `json:"documents,omitempty"`
}

type Member struct {
	Active      bool     `json:"active"`
	EmployeeID  string   `json:"employee_id"`
	Department  string   `json:"department"`
	Groups      []string `json:"groups,omitempty"`
	Positions   []string `json:"positions,omitempty"`
	Clearance   Level    `json:"clearance"`
	PolicyAdmin bool     `json:"policy_admin,omitempty"`
}

// Members are supplied by a trusted directory operator, keyed by the native
// user ID. Request bodies for document operations never contribute identity.
type Policy struct {
	Members   map[string]Member        `json:"members"`
	Space     Scope                    `json:"space,omitempty"`
	Libraries map[string]LibraryPolicy `json:"libraries"`
}

func inspectJSON(dec *json.Decoder, depth int) error {
	if depth > 20 {
		return ErrInvalid
	}
	token, err := dec.Token()
	if err != nil {
		return ErrInvalid
	}
	switch token {
	case json.Delim('{'):
		keys := make(map[string]bool)
		for dec.More() {
			k, err := dec.Token()
			name, isString := k.(string)
			if err != nil || !isString || keys[strings.ToLower(name)] {
				return ErrInvalid
			}
			keys[strings.ToLower(name)] = true
			if err := inspectJSON(dec, depth+1); err != nil {
				return err
			}
		}
		if end, err := dec.Token(); err != nil || end != json.Delim('}') {
			return ErrInvalid
		}
	case json.Delim('['):
		for dec.More() {
			if err := inspectJSON(dec, depth+1); err != nil {
				return err
			}
		}
		if end, err := dec.Token(); err != nil || end != json.Delim(']') {
			return ErrInvalid
		}
	}
	return nil
}

func decodePolicy(raw string) (Policy, error) {
	var out Policy
	if len(raw) == 0 || len(raw) > MaxPolicyBytes || inspectJSON(json.NewDecoder(strings.NewReader(raw)), 0) != nil {
		return out, ErrInvalid
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil || dec.Decode(new(any)) != io.EOF || !validPolicy(out) {
		return Policy{}, ErrInvalid
	}
	return out, nil
}

func validPolicy(p Policy) bool {
	if p.Members == nil || p.Libraries == nil || len(p.Members) > 4000 || len(p.Libraries) > MaxLibraries ||
		!validScope(p.Space) {
		return false
	}
	employee := make(map[string]bool)
	for user, member := range p.Members {
		if !validIdentifier(user) || !validIdentifier(member.EmployeeID) || !validIdentifier(member.Department) ||
			member.Clearance.rank() == 0 || employee[member.EmployeeID] || len(member.Groups) > 100 || len(member.Positions) > 100 {
			return false
		}
		employee[member.EmployeeID] = true
		for _, id := range slices.Concat(member.Groups, member.Positions) {
			if !validIdentifier(id) {
				return false
			}
		}
	}
	for kb, library := range p.Libraries {
		if !validIdentifier(kb) || !validIdentifier(library.Department) || library.Classification.rank() == 0 ||
			!validScope(library.Scope) || len(library.Folders) > 1000 || len(library.Documents) > 4000 {
			return false
		}
		for folder, rule := range library.Folders {
			if folder == "" || !validFolder(folder) || !validScope(rule) {
				return false
			}
		}
		for doc, rule := range library.Documents {
			if !validIdentifier(doc) || !validScope(rule.Scope) || len(rule.Versions) > 200 {
				return false
			}
			for version, scope := range rule.Versions {
				if version <= 0 || !validScope(scope) {
					return false
				}
			}
		}
	}
	return true
}

func validScope(s Scope) bool {
	if s.Classification != "" && s.Classification.rank() == 0 || len(s.Rules) > 200 {
		return false
	}
	saw := make(map[Rule]bool)
	for _, r := range s.Rules {
		if !validAction(r.Action) || !validIdentifier(r.Subject.ID) || saw[r] ||
			(r.Effect != "allow" && r.Effect != "deny") || (r.Effect == "deny" && r.CrossDepartment) {
			return false
		}
		switch r.Subject.Kind {
		case "employee", "department", "group", "position":
		default:
			return false
		}
		saw[r] = true
	}
	return true
}

func memberMatches(member Member, subject Subject) bool {
	switch subject.Kind {
	case "employee":
		return member.EmployeeID == subject.ID
	case "department":
		return member.Department == subject.ID
	case "group":
		return slices.Contains(member.Groups, subject.ID)
	case "position":
		return slices.Contains(member.Positions, subject.ID)
	default:
		return false
	}
}

func evaluate(p Policy, actor Actor, target Resource, action Action) string {
	if !target.NativeAllowed {
		return "native_denied"
	}
	if !requestedResourceOK(target, action) {
		return "invalid_scope"
	}
	if actor.TenantID != target.TenantID || !validIdentifier(actor.UserID) || !actor.Role.IsValid() ||
		((action == Author || action == Review) && !actor.Role.HasPermission(types.TenantRoleContributor)) {
		return "actor_denied"
	}
	member, exists := p.Members[actor.UserID]
	if !exists || !member.Active {
		return "actor_denied"
	}
	library, configured := p.Libraries[target.KBID]
	if !configured {
		return "policy_missing"
	}
	if target.DocID != "" && len(library.Folders) > 0 && !target.FolderKnown {
		return "folder_unknown"
	}
	check := []Scope{p.Space, library.Scope}
	if target.DocID != "" {
		folder := ""
		for part := range strings.SplitSeq(target.FolderID, "/") {
			if folder != "" {
				folder += "/"
			}
			folder += part
			if entry, exists := library.Folders[folder]; exists {
				check = append(check, entry)
			}
		}
		if d, exists := library.Documents[target.DocID]; exists {
			check = append(check, d.Scope)
			if v, exists := d.Versions[target.Version]; exists {
				check = append(check, v)
			}
		}
	}
	maximum := Public.rank()
	missingAllow := false
	crossDepartment := member.Department != library.Department
	for index, scope := range check {
		maximum = max(maximum, scope.Classification.rank())
		// The library itself must explicitly allow the exact action. A child
		// allow can only narrow an already-permitted library scope.
		allowRequired, allowed := index == 1, false
		for _, rule := range scope.Rules {
			if rule.Action != action {
				continue
			}
			if rule.Effect == "allow" {
				allowRequired = true
			}
			if !memberMatches(member, rule.Subject) {
				continue
			}
			if rule.Effect == "deny" {
				return "explicit_deny"
			}
			if !crossDepartment || rule.CrossDepartment {
				allowed = true
			}
		}
		missingAllow = missingAllow || allowRequired && !allowed
	}
	if missingAllow {
		return "not_granted"
	}
	if member.Clearance.rank() < maximum {
		return "clearance"
	}
	return "allowed"
}
