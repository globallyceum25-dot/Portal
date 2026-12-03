// Package rbac is the portal's access-control engine.
//
// Model (NIST RBAC, ANSI/INCITS 359): accounts are assigned roles; a role is a
// set of permissions; a permission is an action on a module over a data scope.
//
//	permission = module + action + scope
//	e.g. requests.approve @ department
//
// Access is denied unless a role grants it (deny by default, OWASP ASVS V4),
// it is decided on the server for every request from the account's current
// roles (never from the sign-in token), and every change is audited.
package rbac

import (
	"fmt"
	"sort"
	"strings"
)

// Module is a portal area access is controlled for.
type Module string

// Action is something that can be done in a module.
type Action string

const (
	ActionView    Action = "view"
	ActionCreate  Action = "create"
	ActionUpdate  Action = "update"
	ActionDelete  Action = "delete"
	ActionApprove Action = "approve"
	ActionExport  Action = "export"
	// Service-request workflow steps.
	ActionReview Action = "review" // LGH IT review: forward to ZTE or reject
	ActionFulfil Action = "fulfil" // acknowledge, start and complete work
)

const (
	ModRequests     Module = "requests"
	ModCatalog      Module = "service_catalog"
	ModTasks        Module = "tasks"
	ModMeetings     Module = "meetings"
	ModAnnounce     Module = "announcements"
	ModKnowledge    Module = "knowledge"
	ModDirectory    Module = "directory"
	ModReports      Module = "reports"
	ModAssistant    Module = "assistant"
	ModUsers        Module = "users"
	ModRoles        Module = "roles"
	ModCompanies    Module = "companies"
	ModAudit        Module = "audit"
	ModIntegrations Module = "integrations"
)

// Scope is how much data a permission covers. Scopes are ordered: a wider
// scope includes everything a narrower one does.
type Scope int

const (
	ScopeNone       Scope = iota
	ScopeOwn              // records the account created or owns
	ScopeDepartment       // records in the account's department of its company
	ScopeCompany          // records in the account's company (plus group-wide items it may read)
	ScopeGroup            // every company
)

var scopeNames = []string{"none", "own", "department", "company", "group"}

func (s Scope) String() string {
	if s < 0 || int(s) >= len(scopeNames) {
		return "none"
	}
	return scopeNames[s]
}

// ParseScope converts a scope name to a Scope.
func ParseScope(v string) (Scope, error) {
	for i, n := range scopeNames {
		if strings.EqualFold(strings.TrimSpace(v), n) && i > 0 {
			return Scope(i), nil
		}
	}
	return ScopeNone, fmt.Errorf("unknown scope %q (use own, department, company or group)", v)
}

func (s Scope) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// ModuleDef describes a module in the permission catalog.
type ModuleDef struct {
	Key         Module   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Actions     []Action `json:"actions"`
	Scopes      []Scope  `json:"scopes"` // scopes that are meaningful for this module
}

var crud = []Action{ActionView, ActionCreate, ActionUpdate, ActionDelete}

func with(base []Action, more ...Action) []Action {
	return append(append([]Action{}, base...), more...)
}

var allScopes = []Scope{ScopeOwn, ScopeDepartment, ScopeCompany, ScopeGroup}
var orgScopes = []Scope{ScopeCompany, ScopeGroup}

// Catalog is the complete list of modules, actions and scopes that roles can
// grant. Granting anything not in the catalog is rejected.
var Catalog = []ModuleDef{
	{ModRequests, "Service requests", "Raise, approve, review and fulfil service requests",
		with(crud, ActionApprove, ActionReview, ActionFulfil, ActionExport), allScopes},
	{ModCatalog, "Service catalog", "The services people can request", crud, orgScopes},
	{ModTasks, "Tasks", "Task manager and meeting action items", with(crud, ActionExport), allScopes},
	{ModMeetings, "Meetings", "Meeting recordings, transcripts and minutes", crud, allScopes},
	{ModAnnounce, "Announcements", "Company and group news", crud, []Scope{ScopeDepartment, ScopeCompany, ScopeGroup}},
	{ModKnowledge, "Knowledge Center", "Policies, SOPs, forms and templates", crud, orgScopes},
	{ModDirectory, "Employee directory", "Staff roster and profiles", with(crud, ActionExport), []Scope{ScopeDepartment, ScopeCompany, ScopeGroup}},
	{ModReports, "Dashboards & reports", "Operational analytics", []Action{ActionView, ActionExport}, orgScopes},
	{ModAssistant, "Portal assistant", "The chat assistant (it only ever sees what the account may see)", []Action{ActionView}, []Scope{ScopeOwn}},
	{ModUsers, "User accounts", "Approve new accounts, assign roles, suspend access", with(crud, ActionApprove), []Scope{ScopeDepartment, ScopeCompany, ScopeGroup}},
	{ModRoles, "Roles & permissions", "Define roles and what they may do", crud, orgScopes},
	{ModCompanies, "Companies", "Group companies (tenants)", crud, []Scope{ScopeGroup}},
	{ModAudit, "Audit log", "Who did what, and when", []Action{ActionView, ActionExport}, orgScopes},
	{ModIntegrations, "Integrations", "Slack hub, document sync and assistant logs", []Action{ActionView, ActionUpdate}, orgScopes},
}

var catalogIndex = func() map[Module]ModuleDef {
	m := make(map[Module]ModuleDef, len(Catalog))
	for _, d := range Catalog {
		m[d.Key] = d
	}
	return m
}()

// Lookup returns a module's catalog entry.
func Lookup(m Module) (ModuleDef, bool) {
	d, ok := catalogIndex[m]
	return d, ok
}

func (d ModuleDef) hasAction(a Action) bool {
	for _, x := range d.Actions {
		if x == a {
			return true
		}
	}
	return false
}

func (d ModuleDef) hasScope(s Scope) bool {
	for _, x := range d.Scopes {
		if x == s {
			return true
		}
	}
	return false
}

// Key is the "module.action" form used in permission maps.
func Key(m Module, a Action) string { return string(m) + "." + string(a) }

// AllKeys lists every module.action in the catalog, sorted.
func AllKeys() []string {
	var out []string
	for _, d := range Catalog {
		for _, a := range d.Actions {
			out = append(out, Key(d.Key, a))
		}
	}
	sort.Strings(out)
	return out
}
