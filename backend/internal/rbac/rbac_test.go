package rbac

import (
	"testing"

	"lyceumconnect/backend/internal/models"
)

func TestSystemRoles_AreValidAgainstCatalog(t *testing.T) {
	for _, r := range SystemRoles() {
		if len(r.Grants) == 0 {
			t.Fatalf("%s has no grants", r.ID)
		}
		for _, g := range r.Grants {
			if _, _, _, err := ParseGrant(g); err != nil {
				t.Fatalf("%s: %v", r.ID, err)
			}
		}
	}
}

func TestSuperAdmin_HoldsEveryPermissionAtWidestScope(t *testing.T) {
	sa := WithSystemRoles(models.User{ID: "u1", TenantID: "lgh"}, models.RoleGroupSuperAdmin)
	for _, d := range Catalog {
		for _, a := range d.Actions {
			if got, want := sa.Perms.Scope(d.Key, a), d.Scopes[len(d.Scopes)-1]; got != want {
				t.Fatalf("%s: got %s want %s", Key(d.Key, a), got, want)
			}
		}
	}
	// Every other built-in role is covered by Super Admin.
	for _, r := range SystemRoles() {
		if ok, missing := Covers(sa.Perms, Resolve([]models.RoleDef{r})); !ok {
			t.Fatalf("super admin does not cover %s: %s", r.ID, missing)
		}
	}
}

func TestCompanyAdmin_IsCompanyBound(t *testing.T) {
	ca := WithSystemRoles(models.User{ID: "u1", TenantID: "acme"}, models.RoleCompanyAdmin)
	if ca.Can(ModCompanies, ActionCreate) {
		t.Fatal("company admin must not manage companies")
	}
	if ca.Scope(ModUsers, ActionApprove) != ScopeCompany {
		t.Fatalf("company admin should approve at company scope, got %s", ca.Scope(ModUsers, ActionApprove))
	}
	if ca.CanOn(ModUsers, ActionApprove, Target{TenantID: "other"}) {
		t.Fatal("company admin approved into another company")
	}
	sa := WithSystemRoles(models.User{}, models.RoleGroupSuperAdmin)
	if ok, _ := Covers(ca.Perms, sa.Perms); ok {
		t.Fatal("company admin must not cover super admin (would allow escalation)")
	}
}

func TestAllows_Scopes(t *testing.T) {
	u := models.User{ID: "me", TenantID: "acme", Department: "Finance"}
	cases := []struct {
		name string
		s    Scope
		a    Action
		t    Target
		want bool
	}{
		{"own record", ScopeOwn, ActionUpdate, Target{TenantID: "acme", OwnerIDs: []string{"me"}}, true},
		{"someone else's record at own scope", ScopeOwn, ActionUpdate, Target{TenantID: "acme", OwnerIDs: []string{"you"}}, false},
		{"same department", ScopeDepartment, ActionView, Target{TenantID: "acme", Department: "finance"}, true},
		{"other department", ScopeDepartment, ActionView, Target{TenantID: "acme", Department: "HR"}, false},
		{"same department name, other company", ScopeDepartment, ActionView, Target{TenantID: "beta", Department: "Finance"}, false},
		{"same company", ScopeCompany, ActionUpdate, Target{TenantID: "acme"}, true},
		{"other company", ScopeCompany, ActionUpdate, Target{TenantID: "beta"}, false},
		{"group-wide record is readable", ScopeCompany, ActionView, Target{TenantID: models.GroupTenantID}, true},
		{"group-wide record is not editable at company scope", ScopeCompany, ActionUpdate, Target{TenantID: models.GroupTenantID}, false},
		{"group scope", ScopeGroup, ActionDelete, Target{TenantID: "beta"}, true},
		{"no grant", ScopeNone, ActionView, Target{TenantID: "acme", OwnerIDs: []string{"me"}}, false},
	}
	for _, c := range cases {
		if got := Allows(c.s, u, c.a, c.t); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestPrincipal_InactiveHasNoAccess(t *testing.T) {
	p := WithSystemRoles(models.User{ID: "u", TenantID: "lgh", Status: models.AccountSuspended}, models.RoleGroupSuperAdmin)
	if p.Can(ModRequests, ActionView) {
		t.Fatal("suspended account kept access")
	}
}

func TestTenantFilter_NoCompanyMatchesNothing(t *testing.T) {
	p := WithSystemRoles(models.User{ID: "u"}, models.RoleEmployee)
	tenant, all := p.TenantFilter(ModTasks, ActionView)
	if all || tenant == "" {
		t.Fatalf("an account without a company must not get an unfiltered list (tenant=%q all=%v)", tenant, all)
	}
}

func TestNormalizeGrants(t *testing.T) {
	g, err := NormalizeGrants([]models.Grant{
		{Module: "tasks", Action: "view", Scope: "own"},
		{Module: "tasks", Action: "view", Scope: "company"},
	})
	if err != nil || len(g) != 1 || g[0].Scope != "company" {
		t.Fatalf("duplicates should collapse to the widest scope: %+v %v", g, err)
	}
	bad := []models.Grant{
		{Module: "nope", Action: "view", Scope: "own"},
		{Module: "tasks", Action: "approve", Scope: "own"},
		{Module: "tasks", Action: "view", Scope: "everything"},
		{Module: "companies", Action: "view", Scope: "company"}, // companies are group-only
	}
	for _, b := range bad {
		if _, err := NormalizeGrants([]models.Grant{b}); err == nil {
			t.Errorf("expected %+v to be rejected", b)
		}
	}
}
