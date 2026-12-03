package access

import (
	"context"
	"strings"

	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// RoleInput is the editable part of a role.
type RoleInput struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	TenantID    string         `json:"tenant_id"` // "" = group-wide (Super Admins only)
	Grants      []models.Grant `json:"grants"`
}

// RoleView is a role plus how many accounts hold it.
type RoleView struct {
	models.RoleDef
	Holders int `json:"holders"`
}

func roleTarget(r models.RoleDef) rbac.Target {
	if r.TenantID == "" {
		return rbac.Target{TenantID: models.GroupTenantID}
	}
	return rbac.Target{TenantID: r.TenantID}
}

// mayEditRole: group-wide roles need group scope; company roles need scope
// over that company.
func mayEditRole(p rbac.Principal, a rbac.Action, r models.RoleDef) bool {
	if r.TenantID == "" {
		return p.Scope(rbac.ModRoles, a) >= rbac.ScopeGroup
	}
	return p.CanOn(rbac.ModRoles, a, roleTarget(r))
}

// ListRoles returns the roles the principal may see: group-wide roles (which
// are assignable everywhere) and the roles of the companies in their scope.
func (s *Service) ListRoles(ctx context.Context, p rbac.Principal) ([]RoleView, error) {
	if !p.Can(rbac.ModRoles, rbac.ActionView) {
		return nil, errf(403, "you don't have permission to view roles")
	}
	rs, err := s.store.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	var out []RoleView
	for _, r := range rs {
		if r.TenantID != "" && !p.CanOn(rbac.ModRoles, rbac.ActionView, roleTarget(r)) {
			continue
		}
		holders, err := s.store.ListUsers(ctx, store.UserFilter{RoleID: r.ID})
		if err != nil {
			return nil, err
		}
		out = append(out, RoleView{RoleDef: r, Holders: len(holders)})
	}
	return out, nil
}

// GetRole returns one role if visible to the principal.
func (s *Service) GetRole(ctx context.Context, p rbac.Principal, id string) (*models.RoleDef, error) {
	if !p.Can(rbac.ModRoles, rbac.ActionView) {
		return nil, errf(403, "you don't have permission to view roles")
	}
	r, err := s.store.GetRole(ctx, id)
	if err != nil {
		return nil, err
	}
	if r == nil || (r.TenantID != "" && !p.CanOn(rbac.ModRoles, rbac.ActionView, roleTarget(*r))) {
		return nil, errf(404, "no such role")
	}
	return r, nil
}

func (s *Service) checkGrants(p rbac.Principal, gs []models.Grant) ([]models.Grant, error) {
	norm, err := rbac.NormalizeGrants(gs)
	if err != nil {
		return nil, errf(400, "%v", err)
	}
	want := rbac.Resolve([]models.RoleDef{{Grants: norm}})
	if ok, missing := rbac.Covers(p.Perms, want); !ok {
		return nil, errf(403, "you can't grant access you don't hold (%s)", missing)
	}
	return norm, nil
}

// CreateRole adds a role. Company-scoped administrators create roles for their
// own company; Super Admins may also create group-wide roles.
func (s *Service) CreateRole(ctx context.Context, p rbac.Principal, in RoleInput) (*models.RoleDef, error) {
	name := clip(in.Name, 80)
	if name == "" {
		return nil, errf(400, "a role needs a name")
	}
	tenant := strings.TrimSpace(in.TenantID)
	if p.Scope(rbac.ModRoles, rbac.ActionCreate) < rbac.ScopeGroup {
		if tenant != "" && tenant != p.User.TenantID {
			return nil, errf(403, "you can only create roles for your own company")
		}
		tenant = p.User.TenantID
	}
	if tenant != "" {
		if _, err := s.requireTenant(ctx, tenant); err != nil {
			return nil, err
		}
	}
	draft := models.RoleDef{TenantID: tenant, Name: name, Description: clip(in.Description, 300), CreatedBy: p.User.ID}
	if !mayEditRole(p, rbac.ActionCreate, draft) {
		return nil, errf(403, "you don't have permission to create this role")
	}
	grants, err := s.checkGrants(p, in.Grants)
	if err != nil {
		return nil, err
	}
	draft.Grants = grants
	s.roles.clear()
	r, err := s.store.CreateRole(ctx, &draft)
	if err == store.ErrConflict {
		return nil, errf(409, "a role called %q already exists", name)
	}
	if err != nil {
		return nil, err
	}
	return r, s.recordRole(ctx, p, "role.created", *r, map[string]any{"grants": grants})
}

// UpdateRole changes a role's name, description and permissions. The change
// applies to every account holding the role on its next request.
func (s *Service) UpdateRole(ctx context.Context, p rbac.Principal, id string, in RoleInput) (*models.RoleDef, error) {
	r, err := s.store.GetRole(ctx, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errf(404, "no such role")
	}
	if r.Locked {
		return nil, errf(403, "%s is built in and can't be edited", r.Name)
	}
	if !mayEditRole(p, rbac.ActionUpdate, *r) {
		return nil, errf(403, "you don't have permission to edit this role")
	}
	if ok, missing := rbac.Covers(p.Perms, rbac.Resolve([]models.RoleDef{*r})); !ok {
		return nil, errf(403, "this role has access you don't hold (%s)", missing)
	}
	grants, err := s.checkGrants(p, in.Grants)
	if err != nil {
		return nil, err
	}
	before := r.Grants
	if name := clip(in.Name, 80); name != "" && !r.System {
		r.Name = name
	}
	r.Description = clip(in.Description, 300)
	r.Grants = grants
	s.roles.clear()
	if err := s.store.UpdateRole(ctx, r); err == store.ErrConflict {
		return nil, errf(409, "a role called %q already exists", r.Name)
	} else if err != nil {
		return nil, err
	}
	return r, s.recordRole(ctx, p, "role.updated", *r, map[string]any{"before": before, "after": grants})
}

// DeleteRole removes a role nobody holds. Built-in roles can't be deleted.
func (s *Service) DeleteRole(ctx context.Context, p rbac.Principal, id string) error {
	r, err := s.store.GetRole(ctx, id)
	if err != nil {
		return err
	}
	if r == nil {
		return errf(404, "no such role")
	}
	if r.System {
		return errf(403, "%s is built in and can't be deleted", r.Name)
	}
	if !mayEditRole(p, rbac.ActionDelete, *r) {
		return errf(403, "you don't have permission to delete this role")
	}
	if ok, missing := rbac.Covers(p.Perms, rbac.Resolve([]models.RoleDef{*r})); !ok {
		return errf(403, "this role has access you don't hold (%s)", missing)
	}
	holders, err := s.store.ListUsers(ctx, store.UserFilter{RoleID: r.ID})
	if err != nil {
		return err
	}
	if len(holders) > 0 {
		return errf(409, "%d account(s) still hold this role; reassign them first", len(holders))
	}
	s.roles.clear()
	if err := s.store.DeleteRole(ctx, r.ID); err != nil {
		return err
	}
	return s.recordRole(ctx, p, "role.deleted", *r, map[string]any{"name": r.Name, "grants": r.Grants})
}

func (s *Service) recordRole(ctx context.Context, p rbac.Principal, action string, r models.RoleDef, meta map[string]any) error {
	tenant := r.TenantID
	if tenant == "" {
		tenant = models.GroupTenantID
	}
	if err := s.store.CreateAudit(ctx, models.AuditEntry{
		TenantID: tenant, ActorID: p.User.ID, ActorRole: p.User.PrimaryRole(),
		Action: action, Target: "role:" + r.ID, Meta: meta,
	}); err != nil {
		return errf(500, "the change was saved but could not be written to the audit log: %v", err)
	}
	return nil
}

// ---- companies ------------------------------------------------------------------

// CreateTenant adds a group company. Only group-scoped administrators can.
func (s *Service) CreateTenant(ctx context.Context, p rbac.Principal, id, name string) (*models.Tenant, error) {
	if p.Scope(rbac.ModCompanies, rbac.ActionCreate) < rbac.ScopeGroup {
		return nil, errf(403, "only Group Super Admins can add companies")
	}
	id = strings.ToLower(strings.TrimSpace(id))
	name = clip(name, 160)
	if id == "" || name == "" {
		return nil, errf(400, "a company needs an id and a name")
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return nil, errf(400, "company id may only use a-z, 0-9 and '-'")
		}
	}
	t, err := s.store.CreateTenant(ctx, &models.Tenant{ID: id, Name: name, Slug: id})
	if err == store.ErrConflict {
		return nil, errf(409, "company %q already exists", id)
	}
	if err != nil {
		return nil, err
	}
	if err := s.store.CreateAudit(ctx, models.AuditEntry{
		TenantID: models.GroupTenantID, ActorID: p.User.ID, ActorRole: p.User.PrimaryRole(),
		Action: "company.created", Target: "company:" + t.ID, Meta: map[string]any{"name": name},
	}); err != nil {
		return nil, errf(500, "company created but the audit log write failed: %v", err)
	}
	return t, nil
}
