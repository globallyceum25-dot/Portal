// Package access manages accounts, roles and the rules around them: who may
// approve whom, which roles they may hand out, and the safeguards an access
// control system needs (ISO/IEC 27001:2022 A.5.15–A.5.18, A.8.2):
//
//   - New accounts start pending, with no access, until an administrator
//     approves them and assigns a company, department and roles.
//   - Segregation of duties: nobody approves, suspends or changes their own
//     account.
//   - No privilege escalation: an administrator can only grant roles, and only
//     manage accounts, whose permissions they hold themselves.
//   - Company Admins act only inside their own company; group-wide authority
//     belongs to Group Super Admins.
//   - The last active Group Super Admin cannot be suspended or demoted.
//   - Every change is written to the audit log.
package access

import (
	"context"
	"fmt"
	"strings"
	"time"

	"lyceumconnect/backend/internal/audit"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// Error carries an HTTP status so handlers can map failures directly.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func errf(code int, format string, a ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// Service is the account and role administration service.
type Service struct {
	store     store.Store
	bootstrap map[string]bool // emails that may become the first Super Admin
	now       func() time.Time
	roles     *roleCache
}

// New builds the service. bootstrapEmails seeds the first Group Super Admin:
// while no active Super Admin exists, signing in with one of these emails
// creates (or promotes) that account to Super Admin.
func New(s store.Store, bootstrapEmails []string) *Service {
	b := map[string]bool{}
	for _, e := range bootstrapEmails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			b[e] = true
		}
	}
	return &Service{store: s, bootstrap: b, now: func() time.Time { return time.Now().UTC() }, roles: newRoleCache(30 * time.Second)}
}

// EnsureSystemRoles creates any missing built-in role and keeps the locked
// Super Admin role complete. Permissions an administrator changed on other
// built-in roles are kept.
func (s *Service) EnsureSystemRoles(ctx context.Context) error {
	defer s.roles.clear()
	for _, def := range rbac.SystemRoles() {
		cur, err := s.store.GetRole(ctx, def.ID)
		if err != nil {
			return err
		}
		if cur == nil {
			d := def
			if _, err := s.store.CreateRole(ctx, &d); err != nil {
				return err
			}
			continue
		}
		changed := false
		if !cur.System || cur.Locked != def.Locked || cur.TenantID != "" {
			cur.System, cur.Locked, cur.TenantID = true, def.Locked, ""
			changed = true
		}
		if cur.Description == "" {
			cur.Description, changed = def.Description, true
		}
		if (def.Locked && !sameGrants(cur.Grants, def.Grants)) || len(cur.Grants) == 0 {
			cur.Grants, changed = def.Grants, true
		}
		if changed {
			if err := s.store.UpdateRole(ctx, cur); err != nil {
				return err
			}
		}
	}
	return nil
}

func sameGrants(a, b []models.Grant) bool {
	na, _ := rbac.NormalizeGrants(a)
	nb, _ := rbac.NormalizeGrants(b)
	if len(na) != len(nb) {
		return false
	}
	for i := range na {
		if na[i] != nb[i] {
			return false
		}
	}
	return true
}

// Principal loads an account and resolves its effective permissions from its
// current roles. Roles that belong to a different company than the account's
// are ignored.
func (s *Service) Principal(ctx context.Context, userID string) (rbac.Principal, error) {
	u, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return rbac.Principal{}, err
	}
	if u == nil {
		return rbac.Principal{}, errf(401, "account not found")
	}
	roles, err := s.rolesOf(ctx, *u)
	if err != nil {
		return rbac.Principal{}, err
	}
	return rbac.Principal{User: *u, Perms: rbac.Resolve(roles)}, nil
}

// PrincipalByEmail resolves an account by email (used to act as a person who
// clicked a button in Slack). Unknown emails are an error.
func (s *Service) PrincipalByEmail(ctx context.Context, email string) (rbac.Principal, error) {
	u, err := s.store.GetUserByEmail(ctx, email)
	if err != nil {
		return rbac.Principal{}, err
	}
	if u == nil {
		return rbac.Principal{}, errf(403, "no portal account for %s", email)
	}
	return s.Principal(ctx, u.ID)
}

func (s *Service) rolesOf(ctx context.Context, u models.User) ([]models.RoleDef, error) {
	var out []models.RoleDef
	for _, id := range u.RoleIDs {
		r, err := s.role(ctx, id)
		if err != nil {
			return nil, err
		}
		if r == nil || (r.TenantID != "" && r.TenantID != u.TenantID) {
			continue
		}
		out = append(out, *r)
	}
	return out, nil
}

// Identity is a verified sign-in from an identity provider.
type Identity struct {
	Email    string
	Name     string
	Provider string // "supabase" | "entra" | "dev"
	// Subject is the provider's stable user ID. When set, the account is bound
	// to it on first sign-in and later sign-ins must present the same one.
	Subject string
}

// SignIn finds or creates the account for a verified identity. New accounts
// are pending with no roles. It never grants access, except to bootstrap the
// first Group Super Admin.
func (s *Service) SignIn(ctx context.Context, id Identity) (*models.User, error) {
	email := strings.TrimSpace(id.Email)
	if email == "" || !strings.Contains(email, "@") {
		return nil, errf(400, "a valid email is required")
	}
	name := strings.TrimSpace(id.Name)
	if name == "" {
		name = email
	}
	now := s.now()
	bind := id.Subject != "" && id.Provider != "" && id.Provider != "dev"
	var u *models.User
	var err error
	if bind {
		if u, err = s.store.GetUserByIdentity(ctx, id.Provider, id.Subject); err != nil {
			return nil, err
		}
	}
	if u == nil {
		if u, err = s.store.GetUserByEmail(ctx, email); err != nil {
			return nil, err
		}
		if u != nil && bind {
			// The email matches an account; it must not already be bound to a
			// different identity at this provider (account takeover attempt, or
			// the person re-registered with the provider).
			linked, err := s.store.IdentityOf(ctx, u.ID, id.Provider)
			if err != nil {
				return nil, err
			}
			if linked != "" && linked != id.Subject {
				_ = s.store.CreateAudit(ctx, models.AuditEntry{TenantID: u.TenantID, ActorID: u.ID,
					Action: "auth.identity_mismatch", Target: "user:" + u.ID, Meta: map[string]any{"provider": id.Provider}})
				return nil, errf(403, "this email is linked to a different %s sign-in; ask an administrator for help", id.Provider)
			}
		}
	}
	created := false
	if u == nil {
		u, err = s.store.CreateUser(ctx, &models.User{Email: email, Name: name, Status: models.AccountPending, LastLoginAt: &now})
		if err == store.ErrConflict {
			u, err = s.store.GetUserByEmail(ctx, email)
		}
		if err != nil {
			return nil, err
		}
		created = true
	}
	if bind {
		if err := s.store.LinkIdentity(ctx, u.ID, id.Provider, id.Subject); err == store.ErrConflict {
			return nil, errf(403, "this email is linked to a different %s sign-in; ask an administrator for help", id.Provider)
		} else if err != nil {
			return nil, err
		}
	}
	u.LastLoginAt = &now
	if u.Name == "" || u.Name == u.Email {
		u.Name = name
	}

	if s.bootstrap[strings.ToLower(email)] && !(u.Status == models.AccountActive && u.HasRole(models.RoleGroupSuperAdmin)) {
		n, err := s.activeSuperAdmins(ctx, "")
		if err != nil {
			return nil, err
		}
		if n == 0 {
			u.Status = models.AccountActive
			if u.TenantID == "" {
				u.TenantID = models.GroupTenantID
			}
			if !u.HasRole(models.RoleGroupSuperAdmin) {
				u.RoleIDs = append([]string{string(models.RoleGroupSuperAdmin)}, u.RoleIDs...)
			}
			u.ReviewedBy, u.ReviewedAt, u.StatusReason = "bootstrap", &now, ""
			if err := s.store.UpdateUser(ctx, u); err != nil {
				return nil, err
			}
			_ = audit.Record(ctx, s.store, *u, "account.bootstrap_super_admin", "user:"+u.ID,
				map[string]any{"provider": id.Provider})
			return u, nil
		}
	}

	if err := s.store.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	action := "auth.sign_in"
	if created {
		action = "account.registered"
	}
	_ = audit.Record(ctx, s.store, *u, action, "user:"+u.ID, map[string]any{"provider": id.Provider, "status": u.Status})
	return u, nil
}

// activeSuperAdmins counts active Group Super Admins other than excludeID.
func (s *Service) activeSuperAdmins(ctx context.Context, excludeID string) (int, error) {
	us, err := s.store.ListUsers(ctx, store.UserFilter{Status: models.AccountActive, RoleID: string(models.RoleGroupSuperAdmin)})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range us {
		if u.ID != excludeID {
			n++
		}
	}
	return n, nil
}

// ---- self service -----------------------------------------------------------

// AccessRequest is what a pending user tells administrators about themselves.
type AccessRequest struct {
	TenantID   string `json:"tenant_id"`
	Department string `json:"department"`
	Note       string `json:"note"`
}

// RequestAccess records which company and department a pending account is
// asking to join, so that company's administrators see it in their queue.
func (s *Service) RequestAccess(ctx context.Context, p rbac.Principal, in AccessRequest) (*models.User, error) {
	u := p.User
	if u.Status != models.AccountPending {
		return nil, errf(409, "only pending accounts can request access")
	}
	t, err := s.store.GetTenant(ctx, strings.TrimSpace(in.TenantID))
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, errf(400, "choose a company from the list")
	}
	u.RequestedTenantID = t.ID
	u.RequestedDepartment = clip(in.Department, 120)
	u.RequestNote = clip(in.Note, 500)
	if err := s.store.UpdateUser(ctx, &u); err != nil {
		return nil, err
	}
	_ = audit.Record(ctx, s.store, u, "account.access_requested", "user:"+u.ID,
		map[string]any{"company": t.ID, "department": u.RequestedDepartment})
	return &u, nil
}

func clip(v string, n int) string {
	v = strings.TrimSpace(v)
	if len([]rune(v)) > n {
		return string([]rune(v)[:n])
	}
	return v
}

// ---- helpers shared by account administration --------------------------------

// subjectTarget is the record an admin acts on when managing an account: its
// company and department (or, while pending, the ones it asked for).
func subjectTarget(u models.User) rbac.Target {
	if u.Status == models.AccountPending || u.Status == models.AccountRejected {
		return rbac.Target{TenantID: u.RequestedTenantID, Department: u.RequestedDepartment}
	}
	return rbac.Target{TenantID: u.TenantID, Department: u.Department}
}

func (s *Service) loadSubject(ctx context.Context, id string) (*models.User, error) {
	u, err := s.store.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errf(404, "no such account")
	}
	return u, nil
}

// mayManage checks the actor can perform the action on the account and holds
// every permission the account currently has (no managing a superior).
func (s *Service) mayManage(ctx context.Context, p rbac.Principal, subject models.User, a rbac.Action) error {
	if subject.ID == p.User.ID {
		return errf(403, "you can't change your own account; ask another administrator")
	}
	if !p.CanOn(rbac.ModUsers, a, subjectTarget(subject)) {
		return errf(403, "this account is outside your authority")
	}
	if subject.Status == models.AccountActive || subject.Status == models.AccountSuspended {
		roles, err := s.rolesOf(ctx, subject)
		if err != nil {
			return err
		}
		if ok, missing := rbac.Covers(p.Perms, rbac.Resolve(roles)); !ok {
			return errf(403, "this account has access you don't hold (%s)", missing)
		}
	}
	return nil
}

// assignable validates a role list for an account in a company and checks the
// actor holds every permission the roles grant.
func (s *Service) assignable(ctx context.Context, p rbac.Principal, tenantID string, roleIDs []string) ([]string, error) {
	seen := map[string]bool{}
	var ids []string
	var roles []models.RoleDef
	for _, id := range roleIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		r, err := s.store.GetRole(ctx, id)
		if err != nil {
			return nil, err
		}
		if r == nil {
			return nil, errf(400, "unknown role %q", id)
		}
		if r.TenantID != "" && r.TenantID != tenantID {
			return nil, errf(400, "role %q belongs to another company", r.Name)
		}
		ids = append(ids, r.ID)
		roles = append(roles, *r)
	}
	if len(ids) == 0 {
		return nil, errf(400, "assign at least one role")
	}
	if ok, missing := rbac.Covers(p.Perms, rbac.Resolve(roles)); !ok {
		return nil, errf(403, "you can't grant access you don't hold (%s)", missing)
	}
	return ids, nil
}

func (s *Service) requireTenant(ctx context.Context, id string) (*models.Tenant, error) {
	t, err := s.store.GetTenant(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, errf(400, "unknown company %q", id)
	}
	return t, nil
}

// guardLastSuperAdmin refuses a change that would leave no active Super Admin.
func (s *Service) guardLastSuperAdmin(ctx context.Context, subject models.User, stillSuperAdmin bool) error {
	if !(subject.Status == models.AccountActive && subject.HasRole(models.RoleGroupSuperAdmin)) || stillSuperAdmin {
		return nil
	}
	n, err := s.activeSuperAdmins(ctx, subject.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return errf(409, "this is the last active Group Super Admin; appoint another first")
	}
	return nil
}

// record writes the audit line for an account change. It is filed under the
// account's company so that company's administrators see it in their log.
func (s *Service) record(ctx context.Context, p rbac.Principal, action string, subject models.User, meta map[string]any) error {
	tenant := subjectTarget(subject).TenantID
	if tenant == "" {
		tenant = p.User.TenantID
	}
	if err := s.store.CreateAudit(ctx, models.AuditEntry{
		TenantID: tenant, ActorID: p.User.ID, ActorRole: p.User.PrimaryRole(),
		Action: action, Target: "user:" + subject.ID, Meta: meta,
	}); err != nil {
		return errf(500, "the change was saved but could not be written to the audit log: %v", err)
	}
	return nil
}
