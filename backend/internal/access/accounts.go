package access

import (
	"context"
	"sort"
	"strings"
	"time"

	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// Decision is an administrator's approval of an account: where it belongs and
// which roles it gets.
type Decision struct {
	TenantID   string   `json:"tenant_id"`
	Department string   `json:"department"`
	RoleIDs    []string `json:"role_ids"`
	Note       string   `json:"note"`
}

// ListUsers returns the accounts the principal may see, optionally filtered by
// status. Company-scoped administrators see their company's accounts plus
// pending accounts that asked to join it.
func (s *Service) ListUsers(ctx context.Context, p rbac.Principal, status models.AccountStatus) ([]models.User, error) {
	if !p.Can(rbac.ModUsers, rbac.ActionView) {
		return nil, errf(403, "you don't have permission to view accounts")
	}
	if status != "" && !status.Valid() {
		return nil, errf(400, "status must be pending, active, suspended or rejected")
	}
	tenant, all := p.TenantFilter(rbac.ModUsers, rbac.ActionView)
	f := store.UserFilter{Status: status}
	if !all {
		f.TenantID = tenant
	}
	us, err := s.store.ListUsers(ctx, f)
	if err != nil {
		return nil, err
	}
	out := make([]models.User, 0, len(us))
	for _, u := range us {
		if p.CanOn(rbac.ModUsers, rbac.ActionView, subjectTarget(u)) || u.ID == p.User.ID {
			out = append(out, u)
		}
	}
	return out, nil
}

// GetUser returns one account if the principal may see it.
func (s *Service) GetUser(ctx context.Context, p rbac.Principal, id string) (*models.User, error) {
	u, err := s.loadSubject(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.ID != p.User.ID && !p.CanOn(rbac.ModUsers, rbac.ActionView, subjectTarget(*u)) {
		return nil, errf(404, "no such account")
	}
	return u, nil
}

// Approve activates a pending (or previously rejected) account in a company
// and department with the given roles.
func (s *Service) Approve(ctx context.Context, p rbac.Principal, id string, d Decision) (*models.User, error) {
	u, err := s.loadSubject(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.ID == p.User.ID {
		return nil, errf(403, "you can't approve your own account; ask another administrator")
	}
	if u.Status != models.AccountPending && u.Status != models.AccountRejected {
		return nil, errf(409, "account is %s, not awaiting approval", u.Status)
	}
	if !p.CanOn(rbac.ModUsers, rbac.ActionApprove, subjectTarget(*u)) && u.RequestedTenantID != "" {
		return nil, errf(403, "this account asked to join a company outside your authority")
	}
	t, err := s.requireTenant(ctx, d.TenantID)
	if err != nil {
		return nil, err
	}
	dept := clip(d.Department, 120)
	if !p.CanOn(rbac.ModUsers, rbac.ActionApprove, rbac.Target{TenantID: t.ID, Department: dept}) {
		return nil, errf(403, "you can't approve accounts into %s", t.Name)
	}
	roleIDs, err := s.assignable(ctx, p, t.ID, d.RoleIDs)
	if err != nil {
		return nil, err
	}
	now := s.now()
	prev := u.Status
	u.Status, u.TenantID, u.Department, u.RoleIDs = models.AccountActive, t.ID, dept, roleIDs
	u.ReviewedBy, u.ReviewedAt, u.StatusReason = p.User.ID, &now, ""
	if err := s.store.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, s.record(ctx, p, "account.approved", *u, map[string]any{
		"previous_status": prev, "company": t.ID, "department": dept, "roles": roleIDs, "note": clip(d.Note, 500),
	})
}

// Reject declines a pending account's request for access.
func (s *Service) Reject(ctx context.Context, p rbac.Principal, id, reason string) (*models.User, error) {
	u, err := s.loadSubject(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.ID == p.User.ID {
		return nil, errf(403, "you can't decide on your own account")
	}
	if u.Status != models.AccountPending {
		return nil, errf(409, "account is %s, not awaiting approval", u.Status)
	}
	if !p.CanOn(rbac.ModUsers, rbac.ActionApprove, subjectTarget(*u)) {
		return nil, errf(403, "this account is outside your authority")
	}
	now := s.now()
	u.Status, u.StatusReason = models.AccountRejected, clip(reason, 500)
	u.ReviewedBy, u.ReviewedAt = p.User.ID, &now
	if err := s.store.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, s.record(ctx, p, "account.rejected", *u, map[string]any{"reason": u.StatusReason})
}

// Suspend revokes an active account's access immediately. The account and its
// history are kept.
func (s *Service) Suspend(ctx context.Context, p rbac.Principal, id, reason string) (*models.User, error) {
	u, err := s.loadSubject(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Status != models.AccountActive {
		return nil, errf(409, "account is %s, not active", u.Status)
	}
	if err := s.mayManage(ctx, p, *u, rbac.ActionUpdate); err != nil {
		return nil, err
	}
	if strings.TrimSpace(reason) == "" {
		return nil, errf(400, "give a reason for the suspension")
	}
	if err := s.guardLastSuperAdmin(ctx, *u, false); err != nil {
		return nil, err
	}
	now := s.now()
	u.Status, u.StatusReason, u.ReviewedBy, u.ReviewedAt = models.AccountSuspended, clip(reason, 500), p.User.ID, &now
	if err := s.store.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, s.record(ctx, p, "account.suspended", *u, map[string]any{"reason": u.StatusReason})
}

// Reactivate restores a suspended account with its existing roles.
func (s *Service) Reactivate(ctx context.Context, p rbac.Principal, id string) (*models.User, error) {
	u, err := s.loadSubject(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Status != models.AccountSuspended {
		return nil, errf(409, "account is %s, not suspended", u.Status)
	}
	if err := s.mayManage(ctx, p, *u, rbac.ActionUpdate); err != nil {
		return nil, err
	}
	now := s.now()
	u.Status, u.StatusReason, u.ReviewedBy, u.ReviewedAt = models.AccountActive, "", p.User.ID, &now
	if err := s.store.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, s.record(ctx, p, "account.reactivated", *u, nil)
}

// SetAccess changes an approved account's company, department and roles.
func (s *Service) SetAccess(ctx context.Context, p rbac.Principal, id string, d Decision) (*models.User, error) {
	u, err := s.loadSubject(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Status != models.AccountActive && u.Status != models.AccountSuspended {
		return nil, errf(409, "account is %s; approve it first", u.Status)
	}
	if err := s.mayManage(ctx, p, *u, rbac.ActionUpdate); err != nil {
		return nil, err
	}
	tenantID := u.TenantID
	if strings.TrimSpace(d.TenantID) != "" {
		tenantID = strings.TrimSpace(d.TenantID)
	}
	t, err := s.requireTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	dept := clip(d.Department, 120)
	if !p.CanOn(rbac.ModUsers, rbac.ActionUpdate, rbac.Target{TenantID: t.ID, Department: dept}) {
		return nil, errf(403, "you can't place accounts in %s", t.Name)
	}
	roleIDs, err := s.assignable(ctx, p, t.ID, d.RoleIDs)
	if err != nil {
		return nil, err
	}
	if err := s.guardLastSuperAdmin(ctx, *u, models.Contains(roleIDs, string(models.RoleGroupSuperAdmin))); err != nil {
		return nil, err
	}
	before := map[string]any{"company": u.TenantID, "department": u.Department, "roles": u.RoleIDs}
	now := s.now()
	u.TenantID, u.Department, u.RoleIDs = t.ID, dept, roleIDs
	u.ReviewedBy, u.ReviewedAt = p.User.ID, &now
	if err := s.store.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, s.record(ctx, p, "account.access_changed", *u, map[string]any{
		"before": before, "after": map[string]any{"company": t.ID, "department": dept, "roles": roleIDs},
	})
}

// Invite is an administrator creating an account ahead of its first sign-in.
// The account is approved straight away; the person signs in with this email.
type Invite struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	Decision
}

func (s *Service) Invite(ctx context.Context, p rbac.Principal, in Invite) (*models.User, error) {
	email := strings.TrimSpace(in.Email)
	if !strings.Contains(email, "@") {
		return nil, errf(400, "a valid email is required")
	}
	t, err := s.requireTenant(ctx, in.TenantID)
	if err != nil {
		return nil, err
	}
	dept := clip(in.Department, 120)
	if !p.CanOn(rbac.ModUsers, rbac.ActionCreate, rbac.Target{TenantID: t.ID, Department: dept}) {
		return nil, errf(403, "you can't add accounts to %s", t.Name)
	}
	roleIDs, err := s.assignable(ctx, p, t.ID, in.RoleIDs)
	if err != nil {
		return nil, err
	}
	now := s.now()
	name := clip(in.Name, 120)
	if name == "" {
		name = email
	}
	u, err := s.store.CreateUser(ctx, &models.User{
		Email: email, Name: name, TenantID: t.ID, Department: dept, RoleIDs: roleIDs,
		Status: models.AccountActive, ReviewedBy: p.User.ID, ReviewedAt: &now,
	})
	if err == store.ErrConflict {
		return nil, errf(409, "an account with this email already exists")
	}
	if err != nil {
		return nil, err
	}
	return u, s.record(ctx, p, "account.invited", *u, map[string]any{"company": t.ID, "department": dept, "roles": roleIDs})
}

// Delete removes an account that never had access (pending or rejected).
// Approved accounts are suspended instead, so their history stays linked.
func (s *Service) Delete(ctx context.Context, p rbac.Principal, id string) error {
	u, err := s.loadSubject(ctx, id)
	if err != nil {
		return err
	}
	if u.ID == p.User.ID {
		return errf(403, "you can't delete your own account")
	}
	if u.Status != models.AccountPending && u.Status != models.AccountRejected {
		return errf(409, "approved accounts can't be deleted; suspend it instead so its history is kept")
	}
	if !p.CanOn(rbac.ModUsers, rbac.ActionDelete, subjectTarget(*u)) {
		return errf(403, "this account is outside your authority")
	}
	if err := s.store.DeleteUser(ctx, u.ID); err != nil {
		return err
	}
	return s.record(ctx, p, "account.deleted", *u, map[string]any{"email": u.Email, "status": u.Status})
}

// ReviewRow is one line of a periodic access review (ISO/IEC 27001 A.5.18).
type ReviewRow struct {
	User        models.User `json:"user"`
	Roles       []string    `json:"roles"`
	Privileged  bool        `json:"privileged"` // can manage accounts, roles or companies
	Flags       []string    `json:"flags"`
	Permissions int         `json:"permissions"`
}

// AccessReview lists approved accounts in scope with their roles and flags
// that need attention: privileged access, no sign-in for 90 days, never
// signed in, or suspended.
func (s *Service) AccessReview(ctx context.Context, p rbac.Principal) ([]ReviewRow, error) {
	us, err := s.ListUsers(ctx, p, "")
	if err != nil {
		return nil, err
	}
	stale := s.now().Add(-90 * 24 * time.Hour)
	var out []ReviewRow
	for _, u := range us {
		if u.Status != models.AccountActive && u.Status != models.AccountSuspended {
			continue
		}
		roles, err := s.rolesOf(ctx, u)
		if err != nil {
			return nil, err
		}
		perms := rbac.Resolve(roles)
		row := ReviewRow{User: u, Permissions: len(perms)}
		for _, r := range roles {
			row.Roles = append(row.Roles, r.Name)
		}
		for _, m := range []rbac.Module{rbac.ModUsers, rbac.ModRoles, rbac.ModCompanies} {
			for _, a := range []rbac.Action{rbac.ActionCreate, rbac.ActionUpdate, rbac.ActionDelete, rbac.ActionApprove} {
				if perms.Scope(m, a) > rbac.ScopeNone {
					row.Privileged = true
				}
			}
		}
		if row.Privileged {
			row.Flags = append(row.Flags, "privileged access")
		}
		switch {
		case u.Status == models.AccountSuspended:
			row.Flags = append(row.Flags, "suspended")
		case u.LastLoginAt == nil:
			row.Flags = append(row.Flags, "never signed in")
		case u.LastLoginAt.Before(stale):
			row.Flags = append(row.Flags, "no sign-in for 90+ days")
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Privileged != out[j].Privileged {
			return out[i].Privileged
		}
		return strings.ToLower(out[i].User.Name) < strings.ToLower(out[j].User.Name)
	})
	return out, nil
}
