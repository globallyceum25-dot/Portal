package rbac

import (
	"fmt"
	"sort"
	"strings"

	"lyceumconnect/backend/internal/models"
)

// Permissions maps "module.action" to the widest scope granted for it.
// A missing key means no access.
type Permissions map[string]Scope

// Scope returns the scope granted for an action on a module.
func (p Permissions) Scope(m Module, a Action) Scope { return p[Key(m, a)] }

// Grants lists the permissions as models.Grant values, sorted.
func (p Permissions) Grants() []models.Grant {
	out := make([]models.Grant, 0, len(p))
	for k, s := range p {
		i := strings.LastIndex(k, ".")
		out = append(out, models.Grant{Module: k[:i], Action: k[i+1:], Scope: s.String()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return out[i].Action < out[j].Action
	})
	return out
}

// ParseGrant validates a grant against the catalog.
func ParseGrant(g models.Grant) (Module, Action, Scope, error) {
	m, a := Module(strings.TrimSpace(g.Module)), Action(strings.TrimSpace(g.Action))
	def, ok := Lookup(m)
	if !ok {
		return "", "", ScopeNone, fmt.Errorf("unknown module %q", g.Module)
	}
	if !def.hasAction(a) {
		return "", "", ScopeNone, fmt.Errorf("module %q has no action %q", m, g.Action)
	}
	s, err := ParseScope(g.Scope)
	if err != nil {
		return "", "", ScopeNone, err
	}
	if !def.hasScope(s) {
		return "", "", ScopeNone, fmt.Errorf("scope %q is not available for %s", s, m)
	}
	return m, a, s, nil
}

// NormalizeGrants validates grants and collapses duplicates to their widest
// scope, returning them sorted.
func NormalizeGrants(gs []models.Grant) ([]models.Grant, error) {
	p := Permissions{}
	for _, g := range gs {
		m, a, s, err := ParseGrant(g)
		if err != nil {
			return nil, err
		}
		if k := Key(m, a); s > p[k] {
			p[k] = s
		}
	}
	return p.Grants(), nil
}

// Resolve merges the grants of every role into the effective permissions.
// When several roles grant the same action, the widest scope wins. Grants
// that no longer match the catalog are ignored (deny by default).
func Resolve(roles []models.RoleDef) Permissions {
	p := Permissions{}
	for _, r := range roles {
		for _, g := range r.Grants {
			m, a, s, err := ParseGrant(g)
			if err != nil {
				continue
			}
			if k := Key(m, a); s > p[k] {
				p[k] = s
			}
		}
	}
	return p
}

// Covers reports whether holder has at least every permission in want, at an
// equal or wider scope. It is the no-privilege-escalation rule: nobody can
// grant, or manage someone with, more access than they hold themselves.
func Covers(holder, want Permissions) (bool, string) {
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if want[k] > holder[k] {
			return false, fmt.Sprintf("%s @ %s", k, want[k])
		}
	}
	return true, ""
}

// Target describes the record an action is performed on.
type Target struct {
	TenantID   string // company that owns it ("lgh" = group-wide)
	Department string // department it belongs to, if any
	OwnerIDs   []string
}

// Principal is an account plus its effective permissions, built for each
// request from the account's current roles.
type Principal struct {
	User  models.User
	Perms Permissions
}

// Active reports whether the account is approved and not suspended.
func (p Principal) Active() bool { return p.User.Status == models.AccountActive }

// Scope returns the scope the principal holds for an action (ScopeNone if none
// or if the account is not active).
func (p Principal) Scope(m Module, a Action) Scope {
	if !p.Active() {
		return ScopeNone
	}
	return p.Perms.Scope(m, a)
}

// Can reports whether the principal may perform the action at all.
func (p Principal) Can(m Module, a Action) bool { return p.Scope(m, a) > ScopeNone }

// CanOn reports whether the principal may perform the action on a record.
func (p Principal) CanOn(m Module, a Action, t Target) bool {
	return Allows(p.Scope(m, a), p.User, a, t)
}

// Allows applies a granted scope to a record:
//
//	own        — the account owns the record
//	department — same company and same department (or own)
//	company    — same company; for "view", also group-wide records
//	group      — anything
func Allows(s Scope, u models.User, a Action, t Target) bool {
	if s <= ScopeNone {
		return false
	}
	for _, id := range t.OwnerIDs {
		if id != "" && id == u.ID {
			return true
		}
	}
	sameCompany := u.TenantID != "" && t.TenantID == u.TenantID
	if a == ActionView && t.TenantID == models.GroupTenantID {
		sameCompany = true // group-wide records are readable company-wide
	}
	switch s {
	case ScopeGroup:
		return true
	case ScopeCompany:
		return sameCompany
	case ScopeDepartment:
		return sameCompany && u.Department != "" && strings.EqualFold(strings.TrimSpace(u.Department), strings.TrimSpace(t.Department))
	}
	return false
}

// TenantFilter is the company a list query must be limited to: "" with all
// true for group scope, otherwise the account's company.
func (p Principal) TenantFilter(m Module, a Action) (tenantID string, all bool) {
	if p.Scope(m, a) >= ScopeGroup {
		return "", true
	}
	if p.User.TenantID == "" {
		// Stores treat "" as "every company"; never let an account without a
		// company fall into that. This ID matches no rows.
		return noTenant, false
	}
	return p.User.TenantID, false
}

const noTenant = "\x00no-company"
