package rbac

import (
	"lyceumconnect/backend/internal/models"
)

func g(m Module, a Action, s Scope) models.Grant {
	return models.Grant{Module: string(m), Action: string(a), Scope: s.String()}
}

func all(m Module, s Scope) []models.Grant {
	def, _ := Lookup(m)
	out := make([]models.Grant, 0, len(def.Actions))
	for _, a := range def.Actions {
		out = append(out, g(m, a, s))
	}
	return out
}

func join(parts ...[]models.Grant) []models.Grant {
	var out []models.Grant
	for _, p := range parts {
		out = append(out, p...)
	}
	n, _ := NormalizeGrants(out)
	return n
}

// employeeBase is what every approved member of staff can do.
func employeeBase() []models.Grant {
	return []models.Grant{
		g(ModRequests, ActionView, ScopeOwn), g(ModRequests, ActionCreate, ScopeOwn),
		g(ModCatalog, ActionView, ScopeCompany),
		g(ModTasks, ActionView, ScopeOwn), g(ModTasks, ActionCreate, ScopeOwn),
		g(ModTasks, ActionUpdate, ScopeOwn), g(ModTasks, ActionDelete, ScopeOwn),
		g(ModMeetings, ActionView, ScopeOwn), g(ModMeetings, ActionCreate, ScopeOwn),
		g(ModAnnounce, ActionView, ScopeCompany),
		g(ModKnowledge, ActionView, ScopeCompany),
		g(ModDirectory, ActionView, ScopeGroup),
		g(ModAssistant, ActionView, ScopeOwn),
	}
}

// superAdminGrants is every action in the catalog at the widest scope the
// module allows.
func superAdminGrants() []models.Grant {
	var out []models.Grant
	for _, d := range Catalog {
		out = append(out, all(d.Key, d.Scopes[len(d.Scopes)-1])...)
	}
	n, _ := NormalizeGrants(out)
	return n
}

// companyAdminGrants is every action at company scope (or the module's
// narrowest scope at or above company), except managing companies, plus the
// standard employee permissions.
func companyAdminGrants() []models.Grant {
	var out []models.Grant
	for _, d := range Catalog {
		if d.Key == ModCompanies {
			continue
		}
		s := ScopeNone
		for _, x := range d.Scopes {
			if x >= ScopeCompany {
				s = x
				break
			}
		}
		if s == ScopeNone {
			s = d.Scopes[len(d.Scopes)-1] // e.g. assistant: own only
		}
		out = append(out, all(d.Key, s)...)
	}
	// Plus everything a standard employee has (e.g. the group-wide directory),
	// so Company Admins can approve staff with the Employee role.
	out = append(out, employeeBase()...)
	n, _ := NormalizeGrants(out)
	return n
}

// SystemRoles are the built-in roles. They mirror the seven roles of the
// Lyceum Connect spec (§9) so existing behaviour carries over. Administrators
// can change the permissions of every built-in role except Group Super Admin,
// and can add their own roles alongside them.
func SystemRoles() []models.RoleDef {
	return []models.RoleDef{
		{ID: string(models.RoleGroupSuperAdmin), Name: "Group Super Admin", System: true, Locked: true,
			Description: "Full access to every module in every company. Cannot be edited.",
			Grants:      superAdminGrants()},
		{ID: string(models.RoleCompanyAdmin), Name: "Company Admin", System: true,
			Description: "Full access within their own company, including approving accounts and managing roles.",
			Grants:      companyAdminGrants()},
		{ID: string(models.RoleHODManager), Name: "HOD / Manager", System: true,
			Description: "Approves their department's requests and sees company reports.",
			Grants: join(employeeBase(),
				[]models.Grant{g(ModRequests, ActionView, ScopeDepartment), g(ModRequests, ActionApprove, ScopeDepartment),
					g(ModTasks, ActionView, ScopeDepartment), g(ModReports, ActionView, ScopeCompany)})},
		{ID: string(models.RoleDeptStaff), Name: "Department Staff", System: true,
			Description: "Works their department's request queue.",
			Grants: join(employeeBase(),
				[]models.Grant{g(ModRequests, ActionView, ScopeDepartment), g(ModRequests, ActionFulfil, ScopeDepartment)})},
		{ID: string(models.RoleLGHITReviewer), Name: "LGH IT Reviewer", System: true,
			Description: "Group IT: reviews IT requests from every company and forwards them to ZTE.",
			Grants: join(employeeBase(),
				[]models.Grant{g(ModRequests, ActionView, ScopeGroup), g(ModRequests, ActionReview, ScopeGroup),
					g(ModRequests, ActionFulfil, ScopeGroup)})},
		{ID: string(models.RoleZTETechnician), Name: "ZTE Technician", System: true,
			Description: "Outsourced IT: fulfils IT requests forwarded by LGH IT.",
			Grants: join(employeeBase(),
				[]models.Grant{g(ModRequests, ActionView, ScopeGroup), g(ModRequests, ActionFulfil, ScopeGroup)})},
		{ID: string(models.RoleEmployee), Name: "Employee", System: true,
			Description: "Standard staff access: raise requests, own tasks and meetings, read company content.",
			Grants:      join(employeeBase())},
	}
}

// SuperAdminGrants exposes the locked Super Admin grant set (used to keep the
// stored copy in step when the catalog grows).
func SuperAdminGrants() []models.Grant { return superAdminGrants() }

// WithSystemRoles builds an active principal holding the given built-in roles
// with their default permissions. It is meant for tests and tools; the API
// always resolves permissions from the stored roles.
func WithSystemRoles(u models.User, ids ...models.Role) Principal {
	var roles []models.RoleDef
	for _, r := range SystemRoles() {
		for _, id := range ids {
			if r.ID == string(id) {
				roles = append(roles, r)
				u.RoleIDs = append(u.RoleIDs, r.ID)
			}
		}
	}
	if u.Status == "" {
		u.Status = models.AccountActive
	}
	return Principal{User: u, Perms: Resolve(roles)}
}
