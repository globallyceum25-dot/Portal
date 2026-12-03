package access

import (
	"context"
	"errors"
	"testing"

	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
	"lyceumconnect/backend/internal/store/storetest"
)

type fixture struct {
	t   *testing.T
	ctx context.Context
	s   store.Store
	svc *Service
}

func setup(t *testing.T) *fixture {
	t.Helper()
	s := storetest.New(t)
	svc := New(s, []string{"root@lgh.lk"})
	ctx := context.Background()
	if err := svc.EnsureSystemRoles(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"acme", "beta"} {
		if _, err := s.CreateTenant(ctx, &models.Tenant{ID: id, Name: id, Slug: id}); err != nil {
			t.Fatal(err)
		}
	}
	return &fixture{t: t, ctx: ctx, s: s, svc: svc}
}

func (f *fixture) signIn(email string) *models.User {
	f.t.Helper()
	u, err := f.svc.SignIn(f.ctx, Identity{Email: email, Provider: "test"})
	if err != nil {
		f.t.Fatal(err)
	}
	return u
}

func (f *fixture) principal(u *models.User) rbac.Principal {
	f.t.Helper()
	p, err := f.svc.Principal(f.ctx, u.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// active creates an approved account directly in the store.
func (f *fixture) active(email, tenant, dept string, roles ...models.Role) rbac.Principal {
	f.t.Helper()
	var ids []string
	for _, r := range roles {
		ids = append(ids, string(r))
	}
	u, err := f.s.CreateUser(f.ctx, &models.User{Email: email, Name: email, TenantID: tenant, Department: dept,
		RoleIDs: ids, Status: models.AccountActive})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.principal(u)
}

func wantCode(t *testing.T, err error, code int) {
	t.Helper()
	var ae *Error
	if !errors.As(err, &ae) || ae.Code != code {
		t.Fatalf("want error %d, got %v", code, err)
	}
}

func TestNewAccountsArePendingWithNoAccess(t *testing.T) {
	f := setup(t)
	u := f.signIn("new.person@acme.com")
	if u.Status != models.AccountPending || len(u.RoleIDs) != 0 {
		t.Fatalf("new account should be pending with no roles: %+v", u)
	}
	p := f.principal(u)
	if p.Can(rbac.ModRequests, rbac.ActionView) {
		t.Fatal("pending account has access")
	}
}

func TestBootstrapCreatesFirstSuperAdminOnlyOnce(t *testing.T) {
	f := setup(t)
	root := f.signIn("ROOT@lgh.lk")
	if root.Status != models.AccountActive || !root.HasRole(models.RoleGroupSuperAdmin) {
		t.Fatalf("bootstrap email should become super admin: %+v", root)
	}
	// Once a Super Admin exists, the bootstrap list grants nothing more: a
	// second sign-in after being suspended stays suspended.
	other := f.active("ops@lgh.lk", "lgh", "", models.RoleGroupSuperAdmin)
	if _, err := f.svc.Suspend(f.ctx, other, root.ID, "test"); err != nil {
		t.Fatal(err)
	}
	again := f.signIn("root@lgh.lk")
	if again.Status != models.AccountSuspended {
		t.Fatalf("bootstrap must not re-activate a suspended admin while another admin exists: %s", again.Status)
	}
}

func TestApprovalFlowAndCompanyBoundaries(t *testing.T) {
	f := setup(t)
	acmeAdmin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)
	newbie := f.signIn("newbie@acme.com")
	if _, err := f.svc.RequestAccess(f.ctx, f.principal(newbie), AccessRequest{TenantID: "acme", Department: "Finance"}); err != nil {
		t.Fatal(err)
	}

	// The acme admin sees the request; a beta admin does not.
	pending, err := f.svc.ListUsers(f.ctx, acmeAdmin, models.AccountPending)
	if err != nil || len(pending) != 1 || pending[0].ID != newbie.ID {
		t.Fatalf("acme admin should see the pending request: %v %+v", err, pending)
	}
	betaAdmin := f.active("admin@beta.com", "beta", "", models.RoleCompanyAdmin)
	if got, _ := f.svc.ListUsers(f.ctx, betaAdmin, models.AccountPending); len(got) != 0 {
		t.Fatalf("beta admin saw acme's pending accounts: %+v", got)
	}
	_, err = f.svc.Approve(f.ctx, betaAdmin, newbie.ID, Decision{TenantID: "beta", RoleIDs: []string{"employee"}})
	wantCode(t, err, 403)

	// Company admin cannot approve into another company.
	_, err = f.svc.Approve(f.ctx, acmeAdmin, newbie.ID, Decision{TenantID: "beta", RoleIDs: []string{"employee"}})
	wantCode(t, err, 403)
	// …nor hand out a role with more access than they hold.
	_, err = f.svc.Approve(f.ctx, acmeAdmin, newbie.ID, Decision{TenantID: "acme", RoleIDs: []string{"group_super_admin"}})
	wantCode(t, err, 403)
	// …and must assign at least one role.
	_, err = f.svc.Approve(f.ctx, acmeAdmin, newbie.ID, Decision{TenantID: "acme"})
	wantCode(t, err, 400)

	u, err := f.svc.Approve(f.ctx, acmeAdmin, newbie.ID, Decision{TenantID: "acme", Department: "Finance", RoleIDs: []string{"employee"}})
	if err != nil {
		t.Fatal(err)
	}
	p := f.principal(u)
	if !p.Active() || !p.Can(rbac.ModRequests, rbac.ActionCreate) || p.Can(rbac.ModUsers, rbac.ActionView) {
		t.Fatalf("approved employee has wrong access: %+v", p.Perms)
	}

	// The change is audited, under acme.
	entries, _ := f.s.RecentAudit(f.ctx, "acme", 50)
	found := false
	for _, e := range entries {
		if e.Action == "account.approved" && e.ActorID == acmeAdmin.User.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("approval was not audited")
	}
}

func TestNoSelfApprovalOrSelfChange(t *testing.T) {
	f := setup(t)
	admin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)
	_, err := f.svc.SetAccess(f.ctx, admin, admin.User.ID, Decision{TenantID: "acme", RoleIDs: []string{"employee"}})
	wantCode(t, err, 403)
	_, err = f.svc.Suspend(f.ctx, admin, admin.User.ID, "x")
	wantCode(t, err, 403)
}

func TestCannotManageSomeoneWithMoreAccess(t *testing.T) {
	f := setup(t)
	acmeAdmin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)
	// A Super Admin who happens to belong to acme is outside the company admin's reach.
	sa := f.active("boss@acme.com", "acme", "", models.RoleGroupSuperAdmin)
	_, err := f.svc.Suspend(f.ctx, acmeAdmin, sa.User.ID, "no")
	wantCode(t, err, 403)
}

func TestLastSuperAdminIsProtected(t *testing.T) {
	f := setup(t)
	a := f.active("a@lgh.lk", "lgh", "", models.RoleGroupSuperAdmin)
	b := f.active("b@lgh.lk", "lgh", "", models.RoleGroupSuperAdmin)
	if _, err := f.svc.Suspend(f.ctx, a, b.User.ID, "leaving"); err != nil {
		t.Fatal(err)
	}
	// Now a is the only active Super Admin; b is suspended. Re-activate b so it
	// can act, then a can't be demoted by b only if a is last — check demotion.
	if _, err := f.svc.Reactivate(f.ctx, a, b.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetAccess(f.ctx, a, b.User.ID, Decision{TenantID: "lgh", RoleIDs: []string{"employee"}}); err != nil {
		t.Fatal(err)
	}
	// a is now the last Super Admin. A second super admin can't exist to try,
	// so call the guard path directly through an account that has users.update
	// at group scope but isn't a super admin: a custom group role.
	r, err := f.svc.CreateRole(f.ctx, a, RoleInput{Name: "Group HR", Grants: []models.Grant{
		{Module: "users", Action: "view", Scope: "group"}, {Module: "users", Action: "update", Scope: "group"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	hr := f.active("hr@lgh.lk", "lgh", "")
	hrUser := hr.User
	hrUser.RoleIDs = []string{r.ID}
	if err := f.s.UpdateUser(f.ctx, &hrUser); err != nil {
		t.Fatal(err)
	}
	// Group HR can't touch the Super Admin anyway (doesn't hold its access).
	_, err = f.svc.Suspend(f.ctx, f.principal(&hrUser), a.User.ID, "x")
	wantCode(t, err, 403)
	// And the guard itself refuses to leave zero Super Admins.
	if err := f.svc.guardLastSuperAdmin(f.ctx, a.User, false); err == nil {
		t.Fatal("expected last-super-admin guard to refuse")
	}
}

func TestSuspensionTakesEffectImmediately(t *testing.T) {
	f := setup(t)
	admin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)
	emp := f.active("emp@acme.com", "acme", "Finance", models.RoleEmployee)
	if _, err := f.svc.Suspend(f.ctx, admin, emp.User.ID, "left the company"); err != nil {
		t.Fatal(err)
	}
	if f.principal(&emp.User).Can(rbac.ModRequests, rbac.ActionView) {
		t.Fatal("suspended account still has access")
	}
}

func TestRoles_CustomRoleLifecycleAndEscalation(t *testing.T) {
	f := setup(t)
	admin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)

	// Company admins can't create group-wide roles or grant group scope.
	r, err := f.svc.CreateRole(f.ctx, admin, RoleInput{Name: "Finance Officer", TenantID: "beta"})
	wantCode(t, err, 403)
	_, err = f.svc.CreateRole(f.ctx, admin, RoleInput{Name: "Spy", Grants: []models.Grant{{Module: "requests", Action: "view", Scope: "group"}}})
	wantCode(t, err, 403)
	_, err = f.svc.CreateRole(f.ctx, admin, RoleInput{Name: "Bad", Grants: []models.Grant{{Module: "requests", Action: "fly", Scope: "own"}}})
	wantCode(t, err, 400)

	r, err = f.svc.CreateRole(f.ctx, admin, RoleInput{Name: "Finance Officer", Grants: []models.Grant{
		{Module: "requests", Action: "view", Scope: "department"}, {Module: "requests", Action: "approve", Scope: "department"},
		{Module: "reports", Action: "view", Scope: "company"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if r.TenantID != "acme" {
		t.Fatalf("company admin's role should belong to acme, got %q", r.TenantID)
	}
	if _, err := f.svc.CreateRole(f.ctx, admin, RoleInput{Name: "finance officer"}); err == nil {
		t.Fatal("duplicate role name accepted")
	}

	// Built-in roles: Super Admin is locked; other built-ins need group scope.
	_, err = f.svc.UpdateRole(f.ctx, admin, "group_super_admin", RoleInput{})
	wantCode(t, err, 403)
	_, err = f.svc.UpdateRole(f.ctx, admin, "employee", RoleInput{})
	wantCode(t, err, 403)
	err = f.svc.DeleteRole(f.ctx, admin, "employee")
	wantCode(t, err, 403)

	// A role in use can't be deleted.
	emp := f.signIn("fo@acme.com")
	if _, err := f.svc.Approve(f.ctx, admin, emp.ID, Decision{TenantID: "acme", Department: "Finance", RoleIDs: []string{"employee", r.ID}}); err != nil {
		t.Fatal(err)
	}
	wantCode(t, f.svc.DeleteRole(f.ctx, admin, r.ID), 409)

	// Editing the role changes the holder's access on their next request.
	if _, err := f.svc.UpdateRole(f.ctx, admin, r.ID, RoleInput{Name: "Finance Officer", Grants: []models.Grant{
		{Module: "reports", Action: "view", Scope: "company"},
	}}); err != nil {
		t.Fatal(err)
	}
	p := f.principal(emp)
	if p.Scope(rbac.ModRequests, rbac.ActionApprove) != rbac.ScopeNone {
		t.Fatal("removed permission still effective")
	}
	if !p.Can(rbac.ModReports, rbac.ActionView) {
		t.Fatal("kept permission lost")
	}
}

func TestDeleteOnlyNeverApprovedAccounts(t *testing.T) {
	f := setup(t)
	admin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)
	emp := f.active("emp@acme.com", "acme", "", models.RoleEmployee)
	wantCode(t, f.svc.Delete(f.ctx, admin, emp.User.ID), 409)
	pend := f.signIn("spam@acme.com")
	if _, err := f.svc.RequestAccess(f.ctx, f.principal(pend), AccessRequest{TenantID: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(f.ctx, admin, pend.ID); err != nil {
		t.Fatal(err)
	}
}

func TestInvitePreApprovesAccount(t *testing.T) {
	f := setup(t)
	admin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)
	u, err := f.svc.Invite(f.ctx, admin, Invite{Email: "hire@acme.com", Name: "New Hire",
		Decision: Decision{TenantID: "acme", Department: "Sales", RoleIDs: []string{"employee"}}})
	if err != nil {
		t.Fatal(err)
	}
	signed := f.signIn("hire@acme.com")
	if signed.ID != u.ID || signed.Status != models.AccountActive {
		t.Fatalf("invited person should sign straight in to an active account: %+v", signed)
	}
}

func TestSignIn_BindsToFirstIdentity(t *testing.T) {
	f := setup(t)
	first, err := f.svc.SignIn(f.ctx, Identity{Email: "pat@acme.com", Provider: "supabase", Subject: "sb-111"})
	if err != nil {
		t.Fatal(err)
	}
	// Someone registers the same email at the provider (a different user ID).
	_, err = f.svc.SignIn(f.ctx, Identity{Email: "pat@acme.com", Provider: "supabase", Subject: "sb-999"})
	wantCode(t, err, 403)
	// The real person still gets in, even if their email changed at the provider.
	again, err := f.svc.SignIn(f.ctx, Identity{Email: "pat.new@acme.com", Provider: "supabase", Subject: "sb-111"})
	if err != nil || again.ID != first.ID {
		t.Fatalf("bound identity should reach the same account: %v %+v", err, again)
	}
	// Another provider can be linked to the same account by email.
	viaEntra, err := f.svc.SignIn(f.ctx, Identity{Email: "pat@acme.com", Provider: "entra", Subject: "oid-1"})
	if err != nil || viaEntra.ID != first.ID {
		t.Fatalf("entra sign-in should link to the same account: %v", err)
	}
}

func TestSignIn_InvitedAccountIsClaimedOnce(t *testing.T) {
	f := setup(t)
	admin := f.active("admin@acme.com", "acme", "", models.RoleCompanyAdmin)
	inv, err := f.svc.Invite(f.ctx, admin, Invite{Email: "hire@acme.com", Decision: Decision{TenantID: "acme", RoleIDs: []string{"employee"}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.SignIn(f.ctx, Identity{Email: "hire@acme.com", Provider: "supabase", Subject: "sb-hire"})
	if err != nil || got.ID != inv.ID {
		t.Fatalf("invitee should claim the account: %v", err)
	}
	_, err = f.svc.SignIn(f.ctx, Identity{Email: "hire@acme.com", Provider: "supabase", Subject: "sb-impostor"})
	wantCode(t, err, 403)
}
