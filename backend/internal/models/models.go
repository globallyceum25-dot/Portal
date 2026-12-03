// Package models holds the core domain types shared across the backend.
// These are the Phase 0 foundation entities: identity, tenancy, and audit.
package models

import "time"

// Role is a role ID. The built-in (system) roles keep the seven role names
// from the Lyceum Connect spec (§9) as their IDs; admin-created roles get
// generated "rol_…" IDs. A Role here is only an identifier — what a role may
// do is defined by its permission grants (see RoleDef and package rbac).
type Role string

const (
	RoleEmployee        Role = "employee"
	RoleDeptStaff       Role = "dept_staff"
	RoleLGHITReviewer   Role = "lgh_it_reviewer"
	RoleZTETechnician   Role = "zte_technician"
	RoleHODManager      Role = "hod_manager"
	RoleCompanyAdmin    Role = "company_admin"
	RoleGroupSuperAdmin Role = "group_super_admin"
)

// GroupTenantID is the holding company. Rows owned by it are group-wide
// (visible to every company), e.g. group announcements and the shared catalog.
const GroupTenantID = "lgh"

// Tenant is a subsidiary company within LGH Group. Every business row in the
// system carries a TenantID for row-level multi-tenant isolation (spec §10).
type Tenant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// AccountStatus is where an account is in its lifecycle. Every new sign-in
// starts as pending and has no access until an administrator approves it
// (ISO/IEC 27001:2022 A.5.16 identity management, A.5.18 access rights).
type AccountStatus string

const (
	AccountPending   AccountStatus = "pending"   // signed in, awaiting approval — no access
	AccountActive    AccountStatus = "active"    // approved; access per assigned roles
	AccountSuspended AccountStatus = "suspended" // access revoked, account kept for audit
	AccountRejected  AccountStatus = "rejected"  // access request declined
)

func (s AccountStatus) Valid() bool {
	return s == AccountPending || s == AccountActive || s == AccountSuspended || s == AccountRejected
}

// User is a portal account. Identity is proven by a sign-in provider
// (Supabase, Microsoft Entra ID, or the local dev login); what the account may
// do comes only from its Status and assigned roles, which live here — never
// from the sign-in token.
type User struct {
	ID         string        `json:"id"`
	Email      string        `json:"email"`
	Name       string        `json:"name"`
	TenantID   string        `json:"tenant_id"`  // company; empty until approved
	Department string        `json:"department"` // used by department-scoped permissions
	RoleIDs    []string      `json:"role_ids"`
	Status     AccountStatus `json:"status"`

	// What a pending user asked for (self-declared; an admin decides).
	RequestedTenantID   string `json:"requested_tenant_id,omitempty"`
	RequestedDepartment string `json:"requested_department,omitempty"`
	RequestNote         string `json:"request_note,omitempty"`

	StatusReason string     `json:"status_reason,omitempty"` // why rejected/suspended
	ReviewedBy   string     `json:"reviewed_by,omitempty"`   // admin who last changed status/access
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// HasRole reports whether the account is assigned the role.
func (u User) HasRole(id Role) bool { return Contains(u.RoleIDs, string(id)) }

// PrimaryRole is the first assigned role, recorded on audit and timeline
// entries for readability. It is never used for authorization.
func (u User) PrimaryRole() Role {
	if len(u.RoleIDs) == 0 {
		return ""
	}
	return Role(u.RoleIDs[0])
}

// Grant is one permission: an action on a module, over a data scope
// (own | department | company | group). See package rbac for the catalog.
type Grant struct {
	Module string `json:"module"`
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// RoleDef is a named set of grants that administrators assign to accounts
// (NIST RBAC: users → roles → permissions). TenantID "" means the role is
// group-wide and assignable in every company; otherwise it belongs to (and is
// only assignable within) that company.
type RoleDef struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	System      bool      `json:"system"` // built in; cannot be deleted
	Locked      bool      `json:"locked"` // built in and not editable (Super Admin)
	Grants      []Grant   `json:"grants"`
	CreatedBy   string    `json:"created_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// AuditEntry is one immutable line in the audit trail. Spec §3.9 requires every
// meaningful action to be logged with actor + timestamp; this is that primitive,
// reused by every module rather than reimplemented per feature.
type AuditEntry struct {
	ID        string         `json:"id"`
	TenantID  string         `json:"tenant_id"`
	ActorID   string         `json:"actor_id"`
	ActorRole Role           `json:"actor_role"`
	Action    string         `json:"action"`           // e.g. "auth.login", "jobcard.status_changed"
	Target    string         `json:"target,omitempty"` // e.g. "jobcard:REQ-2025-048"
	Meta      map[string]any `json:"meta,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}
