// Package store defines the persistence boundary. Everything above it depends
// on this interface, not on Postgres — so the in-memory dev store and the real
// Postgres store are interchangeable, and future modules (Job Cards, Tasks, …)
// extend the same seam.
package store

import (
	"context"
	"errors"

	"lyceumconnect/backend/internal/models"
)

// ErrConflict is returned when a create would duplicate a unique key.
var ErrConflict = errors.New("already exists")

// UserFilter narrows ListUsers. Zero values mean "any".
type UserFilter struct {
	Status   models.AccountStatus
	TenantID string // company the account belongs to, or (for pending) asked for
	RoleID   string
}

type Store interface {
	// Accounts. Get* return (nil, nil) when nothing matches. CreateUser fails
	// with ErrConflict if the email is already registered.
	GetUser(ctx context.Context, id string) (*models.User, error)
	GetUserByEmail(ctx context.Context, email string) (*models.User, error)
	CreateUser(ctx context.Context, u *models.User) (*models.User, error)
	UpdateUser(ctx context.Context, u *models.User) error
	DeleteUser(ctx context.Context, id string) error
	ListUsers(ctx context.Context, f UserFilter) ([]models.User, error)

	// Sign-in identities. An account is linked to at most one subject per
	// provider (e.g. its Supabase user ID), and a subject to one account.
	// LinkIdentity returns ErrConflict if either side is already linked
	// differently.
	GetUserByIdentity(ctx context.Context, provider, subject string) (*models.User, error)
	IdentityOf(ctx context.Context, userID, provider string) (string, error)
	LinkIdentity(ctx context.Context, userID, provider, subject string) error

	// Roles (RBAC). TenantID "" = group-wide role.
	ListRoles(ctx context.Context) ([]models.RoleDef, error)
	GetRole(ctx context.Context, id string) (*models.RoleDef, error)
	CreateRole(ctx context.Context, r *models.RoleDef) (*models.RoleDef, error)
	UpdateRole(ctx context.Context, r *models.RoleDef) error
	DeleteRole(ctx context.Context, id string) error

	// Companies (tenants).
	ListTenants(ctx context.Context) ([]models.Tenant, error)
	GetTenant(ctx context.Context, id string) (*models.Tenant, error)
	CreateTenant(ctx context.Context, t *models.Tenant) (*models.Tenant, error)

	// Audit trail (spec §3.9)
	CreateAudit(ctx context.Context, e models.AuditEntry) error
	RecentAudit(ctx context.Context, tenantID string, limit int) ([]models.AuditEntry, error)

	// Service catalog (spec §3.1). "lgh" services are group-wide and visible to
	// every tenant; others are scoped to their own tenant.
	// ListServices returns services of every status; "" lists all companies.
	ListServices(ctx context.Context, tenantID string) ([]models.Service, error)
	GetService(ctx context.Context, id string) (*models.Service, error)
	CreateService(ctx context.Context, s *models.Service) error // ErrConflict if the ID exists
	UpdateService(ctx context.Context, s *models.Service) error
	DeleteService(ctx context.Context, id string) error

	// Catalog categories and versioned request forms.
	ListCategories(ctx context.Context) ([]models.Category, error)
	UpsertCategory(ctx context.Context, c *models.Category) error
	DeleteCategory(ctx context.Context, id string) error
	GetForm(ctx context.Context, serviceID string, version int) (*models.ServiceForm, error)
	ListForms(ctx context.Context, serviceID string) ([]models.ServiceForm, error)
	SaveForm(ctx context.Context, f *models.ServiceForm) error // insert or replace (serviceID, version)

	// Request attachments: upload metadata, and file bytes for the built-in
	// blob store (used when no external object storage is configured).
	CreateUpload(ctx context.Context, u *models.Upload) error
	GetUpload(ctx context.Context, id string) (*models.Upload, error)
	UpdateUpload(ctx context.Context, u *models.Upload) error
	PutBlob(ctx context.Context, key, contentType string, data []byte) error
	GetBlob(ctx context.Context, key string) ([]byte, string, error)

	// Job Cards (spec §3.2). CreateJobCard uses j.Ref when it's set (the
	// lifecycle issues references with NextRef) and returns ErrConflict if
	// that reference already exists; with no Ref it assigns a legacy one.
	CreateJobCard(ctx context.Context, j *models.JobCard) (*models.JobCard, error)
	// GetJobCard looks a request up by reference, ignoring letter case.
	GetJobCard(ctx context.Context, ref string) (*models.JobCard, error)
	// NextRef returns the next number for a reference prefix in a year,
	// atomically (1, 2, 3 … per prefix per year).
	NextRef(ctx context.Context, prefix string, year int) (int64, error)
	ListJobCardsByRequester(ctx context.Context, requesterID string) ([]models.JobCard, error)
	ListJobCardsByQueue(ctx context.Context, tenantID string, queue models.Queue) ([]models.JobCard, error)
	UpdateJobCard(ctx context.Context, j *models.JobCard) error

	// Knowledge Center documents (spec §4). Visible = group ("lgh") + own tenant.
	ListDocuments(ctx context.Context, tenantID string) ([]models.Document, error)
	GetDocument(ctx context.Context, id string) (*models.Document, error)
	UpsertDocument(ctx context.Context, d *models.Document) error // sync + read updates

	// Announcements (spec §7).
	ListAnnouncements(ctx context.Context, tenantID string) ([]models.Announcement, error)
	GetAnnouncement(ctx context.Context, id string) (*models.Announcement, error)
	CreateAnnouncement(ctx context.Context, a *models.Announcement) (*models.Announcement, error)
	UpdateAnnouncement(ctx context.Context, a *models.Announcement) error

	// Meetings + Tasks (spec §5).
	CreateMeeting(ctx context.Context, m *models.Meeting) (*models.Meeting, error)
	GetMeeting(ctx context.Context, id string) (*models.Meeting, error)
	ListMeetings(ctx context.Context, tenantID string) ([]models.Meeting, error)
	UpdateMeeting(ctx context.Context, m *models.Meeting) error
	CreateTask(ctx context.Context, t *models.Task) (*models.Task, error)
	GetTask(ctx context.Context, id string) (*models.Task, error)
	ListTasks(ctx context.Context, tenantID string) ([]models.Task, error)
	UpdateTask(ctx context.Context, t *models.Task) error

	// Portal Bot conversation logs (spec §13.5). Stored PII-masked for audit and
	// model-improvement review; scoped to the tenant.
	CreateBotLog(ctx context.Context, l *models.BotConversationLog) (*models.BotConversationLog, error)
	ListBotLogs(ctx context.Context, tenantID string, limit int) ([]models.BotConversationLog, error)

	// Ping reports store health for /healthz.
	Ping(ctx context.Context) error
	Kind() string
	Close()
}
