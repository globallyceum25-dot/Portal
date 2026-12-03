package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"lyceumconnect/backend/internal/models"
)

// Postgres is the production Store. It is selected automatically when
// DATABASE_URL is set. Schema lives in db/migrations/0001_init.sql; every table
// carries tenant_id for row-level isolation (spec §10 multi-tenancy).
type Postgres struct{ pool *pgxpool.Pool }

// NewPostgres opens a pooled connection and verifies connectivity. schema,
// when set, is the Postgres schema the backend's tables live in (e.g.
// "lyceum_api" inside a shared Supabase database); every connection gets
// search_path = schema, extensions, public so unqualified table names resolve
// there and pgcrypto (Supabase keeps it in "extensions") still works.
func NewPostgres(ctx context.Context, dsn, schema string) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if schema != "" {
		path, err := SearchPath(schema)
		if err != nil {
			return nil, err
		}
		cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
			_, err := c.Exec(ctx, "SET search_path TO "+path)
			return err
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool: pool}, nil
}

// SearchPath validates a schema name and returns the quoted search_path value
// for it: the schema first, then Supabase's "extensions", then "public".
func SearchPath(schema string) (string, error) {
	if !validSchema.MatchString(schema) {
		return "", fmt.Errorf("invalid DB_SCHEMA %q (use lowercase letters, digits and _)", schema)
	}
	return `"` + schema + `", extensions, public`, nil
}

var validSchema = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func (p *Postgres) Kind() string                   { return "postgres" }
func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }
func (p *Postgres) Close()                         { p.pool.Close() }

// ---- Accounts ----------------------------------------------------------------

const userCols = `u.id, u.email, u.name, coalesce(u.tenant_id, ''), u.department, u.status,
	coalesce(u.requested_tenant_id, ''), u.requested_department, u.request_note, u.status_reason,
	coalesce(u.reviewed_by, ''), u.reviewed_at, u.last_login_at, u.created_at, u.updated_at,
	coalesce((SELECT array_agg(ur.role_id ORDER BY ur.position, ur.granted_at)
	            FROM user_roles ur WHERE ur.user_id = u.id), '{}')`

type rowScanner interface{ Scan(dest ...any) error }

func scanUser(r rowScanner) (*models.User, error) {
	var u models.User
	var status string
	if err := r.Scan(&u.ID, &u.Email, &u.Name, &u.TenantID, &u.Department, &status,
		&u.RequestedTenantID, &u.RequestedDepartment, &u.RequestNote, &u.StatusReason,
		&u.ReviewedBy, &u.ReviewedAt, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt, &u.RoleIDs); err != nil {
		return nil, err
	}
	u.Status = models.AccountStatus(status)
	return &u, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (p *Postgres) GetUser(ctx context.Context, id string) (*models.User, error) {
	u, err := scanUser(p.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func (p *Postgres) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	u, err := scanUser(p.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE lower(u.email) = lower($1)`, strings.TrimSpace(email)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func (p *Postgres) CreateUser(ctx context.Context, u *models.User) (*models.User, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx,
		`INSERT INTO users (email, name, tenant_id, department, status, requested_tenant_id,
		                    requested_department, request_note, status_reason, reviewed_by, reviewed_at, last_login_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		 RETURNING id`,
		strings.TrimSpace(u.Email), u.Name, nullable(u.TenantID), u.Department, string(u.Status),
		nullable(u.RequestedTenantID), u.RequestedDepartment, u.RequestNote, u.StatusReason,
		nullable(u.ReviewedBy), u.ReviewedAt, u.LastLoginAt).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	if err := replaceUserRoles(ctx, tx, id, u.RoleIDs, u.ReviewedBy); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return p.GetUser(ctx, id)
}

func (p *Postgres) UpdateUser(ctx context.Context, u *models.User) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx,
		`UPDATE users SET name=$2, tenant_id=$3, department=$4, status=$5, requested_tenant_id=$6,
		        requested_department=$7, request_note=$8, status_reason=$9, reviewed_by=$10,
		        reviewed_at=$11, last_login_at=$12, updated_at=now()
		  WHERE id=$1`,
		u.ID, u.Name, nullable(u.TenantID), u.Department, string(u.Status), nullable(u.RequestedTenantID),
		u.RequestedDepartment, u.RequestNote, u.StatusReason, nullable(u.ReviewedBy), u.ReviewedAt, u.LastLoginAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("no user %s", u.ID)
	}
	if err := replaceUserRoles(ctx, tx, u.ID, u.RoleIDs, u.ReviewedBy); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// replaceUserRoles sets the account's roles, keeping the original grant time
// and grantor for roles it already had.
func replaceUserRoles(ctx context.Context, tx pgx.Tx, userID string, roleIDs []string, by string) error {
	if roleIDs == nil {
		roleIDs = []string{}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_roles WHERE user_id=$1 AND NOT (role_id = ANY($2))`, userID, roleIDs); err != nil {
		return err
	}
	b := &pgx.Batch{}
	for i, r := range roleIDs {
		b.Queue(`INSERT INTO user_roles (user_id, role_id, position, granted_by) VALUES ($1, $2, $3, $4)
			 ON CONFLICT (user_id, role_id) DO UPDATE SET position = EXCLUDED.position`,
			userID, r, i, nullable(by))
	}
	return tx.SendBatch(ctx, b).Close()
}

func (p *Postgres) DeleteUser(ctx context.Context, id string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, id)
	return err
}

func (p *Postgres) ListUsers(ctx context.Context, f UserFilter) ([]models.User, error) {
	rows, err := p.pool.Query(ctx,
		`SELECT `+userCols+` FROM users u
		  WHERE ($1 = '' OR u.status = $1)
		    AND ($2 = '' OR u.tenant_id = $2 OR u.requested_tenant_id = $2)
		    AND ($3 = '' OR EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id = $3))
		  ORDER BY u.created_at DESC`,
		string(f.Status), f.TenantID, f.RoleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// ---- Sign-in identities --------------------------------------------------------

func (p *Postgres) GetUserByIdentity(ctx context.Context, provider, subject string) (*models.User, error) {
	u, err := scanUser(p.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users u
		JOIN user_identities i ON i.user_id = u.id WHERE i.provider = $1 AND i.subject = $2`, provider, subject))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func (p *Postgres) IdentityOf(ctx context.Context, userID, provider string) (string, error) {
	var sub string
	err := p.pool.QueryRow(ctx, `SELECT subject FROM user_identities WHERE user_id = $1 AND provider = $2`, userID, provider).Scan(&sub)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return sub, err
}

func (p *Postgres) LinkIdentity(ctx context.Context, userID, provider, subject string) error {
	tag, err := p.pool.Exec(ctx,
		`INSERT INTO user_identities (user_id, provider, subject) VALUES ($1, $2, $3)
		 ON CONFLICT (provider, subject) DO NOTHING`, userID, provider, subject)
	if err != nil {
		if isUniqueViolation(err) { // the account already has another subject for this provider
			return ErrConflict
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		var owner string
		if err := p.pool.QueryRow(ctx, `SELECT user_id FROM user_identities WHERE provider=$1 AND subject=$2`, provider, subject).Scan(&owner); err != nil {
			return err
		}
		if owner != userID {
			return ErrConflict
		}
	}
	return nil
}

// ---- Roles -------------------------------------------------------------------

func (p *Postgres) ListRoles(ctx context.Context) ([]models.RoleDef, error) {
	rows, err := p.pool.Query(ctx,
		`SELECT id, coalesce(tenant_id, ''), name, description, system, locked, coalesce(created_by, ''), created_at, updated_at
		   FROM roles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []models.RoleDef
	for rows.Next() {
		var r models.RoleDef
		if err := rows.Scan(&r.ID, &r.TenantID, &r.Name, &r.Description, &r.System, &r.Locked, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	grants, err := p.allGrants(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Grants = grants[out[i].ID]
	}
	return out, nil
}

func (p *Postgres) allGrants(ctx context.Context) (map[string][]models.Grant, error) {
	rows, err := p.pool.Query(ctx, `SELECT role_id, module, action, scope FROM role_grants ORDER BY module, action`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]models.Grant{}
	for rows.Next() {
		var id string
		var g models.Grant
		if err := rows.Scan(&id, &g.Module, &g.Action, &g.Scope); err != nil {
			return nil, err
		}
		out[id] = append(out[id], g)
	}
	return out, rows.Err()
}

func (p *Postgres) GetRole(ctx context.Context, id string) (*models.RoleDef, error) {
	var r models.RoleDef
	err := p.pool.QueryRow(ctx,
		`SELECT id, coalesce(tenant_id, ''), name, description, system, locked, coalesce(created_by, ''), created_at, updated_at
		   FROM roles WHERE id=$1`, id).
		Scan(&r.ID, &r.TenantID, &r.Name, &r.Description, &r.System, &r.Locked, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := p.pool.Query(ctx, `SELECT module, action, scope FROM role_grants WHERE role_id=$1 ORDER BY module, action`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g models.Grant
		if err := rows.Scan(&g.Module, &g.Action, &g.Scope); err != nil {
			return nil, err
		}
		r.Grants = append(r.Grants, g)
	}
	return &r, rows.Err()
}

func (p *Postgres) CreateRole(ctx context.Context, r *models.RoleDef) (*models.RoleDef, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var id string
	if r.ID != "" {
		err = tx.QueryRow(ctx,
			`INSERT INTO roles (id, tenant_id, name, description, system, locked, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			r.ID, nullable(r.TenantID), r.Name, r.Description, r.System, r.Locked, nullable(r.CreatedBy)).Scan(&id)
	} else {
		err = tx.QueryRow(ctx,
			`INSERT INTO roles (tenant_id, name, description, system, locked, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			nullable(r.TenantID), r.Name, r.Description, r.System, r.Locked, nullable(r.CreatedBy)).Scan(&id)
	}
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	if err := replaceGrants(ctx, tx, id, r.Grants); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return p.GetRole(ctx, id)
}

func (p *Postgres) UpdateRole(ctx context.Context, r *models.RoleDef) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx,
		`UPDATE roles SET name=$2, description=$3, system=$4, locked=$5, updated_at=now() WHERE id=$1`,
		r.ID, r.Name, r.Description, r.System, r.Locked)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("no role %s", r.ID)
	}
	if err := replaceGrants(ctx, tx, r.ID, r.Grants); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func replaceGrants(ctx context.Context, tx pgx.Tx, roleID string, gs []models.Grant) error {
	if _, err := tx.Exec(ctx, `DELETE FROM role_grants WHERE role_id=$1`, roleID); err != nil {
		return err
	}
	// One round trip for all grants (matters on a remote database).
	b := &pgx.Batch{}
	for _, g := range gs {
		b.Queue(`INSERT INTO role_grants (role_id, module, action, scope) VALUES ($1, $2, $3, $4)`,
			roleID, g.Module, g.Action, g.Scope)
	}
	return tx.SendBatch(ctx, b).Close()
}

func (p *Postgres) DeleteRole(ctx context.Context, id string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM roles WHERE id=$1`, id)
	return err
}

// ---- Companies ---------------------------------------------------------------

func (p *Postgres) ListTenants(ctx context.Context) ([]models.Tenant, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, name, slug FROM tenants ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Tenant
	for rows.Next() {
		var t models.Tenant
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) GetTenant(ctx context.Context, id string) (*models.Tenant, error) {
	var t models.Tenant
	err := p.pool.QueryRow(ctx, `SELECT id, name, slug FROM tenants WHERE id=$1`, id).Scan(&t.ID, &t.Name, &t.Slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

func (p *Postgres) CreateTenant(ctx context.Context, t *models.Tenant) (*models.Tenant, error) {
	_, err := p.pool.Exec(ctx, `INSERT INTO tenants (id, name, slug) VALUES ($1, $2, $3)`, t.ID, t.Name, t.Slug)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	cp := *t
	return &cp, nil
}

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func (p *Postgres) CreateAudit(ctx context.Context, e models.AuditEntry) error {
	meta, _ := json.Marshal(e.Meta)
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	_, err := p.pool.Exec(ctx,
		`INSERT INTO audit_log (tenant_id, actor_id, actor_role, action, target, meta, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		e.TenantID, e.ActorID, e.ActorRole, e.Action, e.Target, meta, e.CreatedAt)
	return err
}

// ---- Service catalog -------------------------------------------------------------

// scanService reads a services row: the JSONB doc when present, else the
// legacy columns (services created before the catalog module).
func scanService(r rowScanner) (*models.Service, error) {
	var s models.Service
	var doc []byte
	var status string
	if err := r.Scan(&s.ID, &s.TenantID, &s.Name, &s.Category, &s.Department, &s.SLAHours,
		&s.LGHITReviewRequired, &s.ApprovalRequired, &status, &doc); err != nil {
		return nil, err
	}
	if len(doc) > 0 {
		var full models.Service
		if err := json.Unmarshal(doc, &full); err == nil {
			full.ID, full.TenantID = s.ID, s.TenantID
			return &full, nil
		}
	}
	s.Status = models.ServiceStatus(status)
	return &s, nil
}

const serviceCols = `id, tenant_id, name, category, department, sla_hours, lgh_it_review_required, approval_required, status, doc`

func (p *Postgres) ListServices(ctx context.Context, tenantID string) ([]models.Service, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+serviceCols+` FROM services
		WHERE $1 = '' OR tenant_id = 'lgh' OR tenant_id = $1 ORDER BY name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Service
	for rows.Next() {
		s, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (p *Postgres) GetService(ctx context.Context, id string) (*models.Service, error) {
	s, err := scanService(p.pool.QueryRow(ctx, `SELECT `+serviceCols+` FROM services WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return s, err
}

func (p *Postgres) CreateService(ctx context.Context, s *models.Service) error {
	now := time.Now().UTC()
	s.CreatedAt, s.UpdatedAt = now, now
	doc, _ := json.Marshal(s)
	_, err := p.pool.Exec(ctx, `INSERT INTO services (id, tenant_id, name, category, department, sla_hours,
		lgh_it_review_required, approval_required, status, doc, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		s.ID, s.TenantID, s.Name, s.Category, s.Department, s.SLAHours, s.LGHITReviewRequired, s.ApprovalRequired, string(s.Status), doc, now)
	if isUniqueViolation(err) {
		return ErrConflict
	}
	return err
}

func (p *Postgres) UpdateService(ctx context.Context, s *models.Service) error {
	s.UpdatedAt = time.Now().UTC()
	doc, _ := json.Marshal(s)
	tag, err := p.pool.Exec(ctx, `UPDATE services SET tenant_id=$2, name=$3, category=$4, department=$5, sla_hours=$6,
		lgh_it_review_required=$7, approval_required=$8, status=$9, doc=$10, updated_at=$11 WHERE id=$1`,
		s.ID, s.TenantID, s.Name, s.Category, s.Department, s.SLAHours, s.LGHITReviewRequired, s.ApprovalRequired, string(s.Status), doc, s.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("no service %s", s.ID)
	}
	return nil
}

func (p *Postgres) DeleteService(ctx context.Context, id string) error {
	if _, err := p.pool.Exec(ctx, `DELETE FROM service_forms WHERE service_id=$1`, id); err != nil {
		return err
	}
	_, err := p.pool.Exec(ctx, `DELETE FROM services WHERE id=$1`, id)
	return err
}

func (p *Postgres) ListCategories(ctx context.Context) ([]models.Category, error) {
	rows, err := p.pool.Query(ctx, `SELECT doc FROM catalog_categories ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Category
	for rows.Next() {
		var doc []byte
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var c models.Category
		if err := json.Unmarshal(doc, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) UpsertCategory(ctx context.Context, c *models.Category) error {
	doc, _ := json.Marshal(c)
	_, err := p.pool.Exec(ctx, `INSERT INTO catalog_categories (id, tenant_id, sort, doc) VALUES ($1,$2,$3,$4)
		ON CONFLICT (id) DO UPDATE SET tenant_id=EXCLUDED.tenant_id, sort=EXCLUDED.sort, doc=EXCLUDED.doc`,
		c.ID, c.TenantID, c.Sort, doc)
	return err
}

func (p *Postgres) DeleteCategory(ctx context.Context, id string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM catalog_categories WHERE id=$1`, id)
	return err
}

func (p *Postgres) GetForm(ctx context.Context, serviceID string, version int) (*models.ServiceForm, error) {
	var doc []byte
	err := p.pool.QueryRow(ctx, `SELECT doc FROM service_forms WHERE service_id=$1 AND version=$2`, serviceID, version).Scan(&doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f models.ServiceForm
	return &f, json.Unmarshal(doc, &f)
}

func (p *Postgres) ListForms(ctx context.Context, serviceID string) ([]models.ServiceForm, error) {
	rows, err := p.pool.Query(ctx, `SELECT doc FROM service_forms WHERE service_id=$1 ORDER BY version`, serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.ServiceForm
	for rows.Next() {
		var doc []byte
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var f models.ServiceForm
		if err := json.Unmarshal(doc, &f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveForm(ctx context.Context, f *models.ServiceForm) error {
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	doc, _ := json.Marshal(f)
	_, err := p.pool.Exec(ctx, `INSERT INTO service_forms (service_id, version, status, doc, created_at) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (service_id, version) DO UPDATE SET status=EXCLUDED.status, doc=EXCLUDED.doc`,
		f.ServiceID, f.Version, f.Status, doc, f.CreatedAt)
	return err
}

// uploadDoc stores the storage key too (it's hidden from JSON responses).
type uploadDoc struct {
	models.Upload
	Key string `json:"storage_key"`
}

func (p *Postgres) CreateUpload(ctx context.Context, u *models.Upload) error {
	doc, _ := json.Marshal(uploadDoc{Upload: *u, Key: u.StorageKey})
	_, err := p.pool.Exec(ctx, `INSERT INTO uploads (id, owner_id, tenant_id, job_ref, created_at, doc) VALUES ($1,$2,$3,$4,$5,$6)`,
		u.ID, u.OwnerID, u.TenantID, nullable(u.JobRef), u.CreatedAt, doc)
	return err
}

func (p *Postgres) GetUpload(ctx context.Context, id string) (*models.Upload, error) {
	var doc []byte
	err := p.pool.QueryRow(ctx, `SELECT doc FROM uploads WHERE id=$1`, id).Scan(&doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d uploadDoc
	if err := json.Unmarshal(doc, &d); err != nil {
		return nil, err
	}
	d.Upload.StorageKey = d.Key
	return &d.Upload, nil
}

func (p *Postgres) UpdateUpload(ctx context.Context, u *models.Upload) error {
	doc, _ := json.Marshal(uploadDoc{Upload: *u, Key: u.StorageKey})
	_, err := p.pool.Exec(ctx, `UPDATE uploads SET job_ref=$2, doc=$3 WHERE id=$1`, u.ID, nullable(u.JobRef), doc)
	return err
}

func (p *Postgres) PutBlob(ctx context.Context, key, contentType string, data []byte) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO attachment_blobs (key, content_type, data) VALUES ($1,$2,$3)
		ON CONFLICT (key) DO UPDATE SET content_type=EXCLUDED.content_type, data=EXCLUDED.data`, key, contentType, data)
	return err
}

func (p *Postgres) GetBlob(ctx context.Context, key string) ([]byte, string, error) {
	var data []byte
	var ct string
	err := p.pool.QueryRow(ctx, `SELECT data, content_type FROM attachment_blobs WHERE key=$1`, key).Scan(&data, &ct)
	return data, ct, err
}

// Job Cards are stored as a row of scalar columns plus a JSONB `doc` holding the
// full aggregate (timeline, approval, csat). Phase 1 favours this over full
// normalisation; the columns that are queried/filtered are promoted to real
// columns, the rest ride in the document.
func (p *Postgres) CreateJobCard(ctx context.Context, j *models.JobCard) (*models.JobCard, error) {
	if j.Ref == "" {
		// Legacy numbering (lpad never truncates here: values ≥ 10000 keep all digits).
		var ref string
		if err := p.pool.QueryRow(ctx,
			`SELECT 'REQ-' || extract(year from now())::int || '-' ||
			        CASE WHEN n < 10000 THEN lpad(n::text, 4, '0') ELSE n::text END
			   FROM (SELECT nextval('job_ref_seq') AS n) s`).Scan(&ref); err != nil {
			return nil, err
		}
		j.Ref = ref
	}
	j.Ref = strings.ToUpper(j.Ref)
	now := time.Now().UTC()
	j.CreatedAt, j.UpdatedAt = now, now
	doc, _ := json.Marshal(j)
	_, err := p.pool.Exec(ctx,
		`INSERT INTO job_cards (ref, tenant_id, requester_id, queue, status, doc)
		 VALUES ($1,$2,$3,$4,$5,$6)`,
		j.Ref, j.TenantID, j.RequesterID, j.Queue, j.Status, doc)
	if isUniqueViolation(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	out := *j
	return &out, nil
}

// NextRef increments the counter for a prefix and year in one statement, so
// concurrent submissions never get the same number.
func (p *Postgres) NextRef(ctx context.Context, prefix string, year int) (int64, error) {
	var n int64
	err := p.pool.QueryRow(ctx, `INSERT INTO ref_counters (prefix, year, last) VALUES ($1, $2, 1)
		ON CONFLICT (prefix, year) DO UPDATE SET last = ref_counters.last + 1, updated_at = now()
		RETURNING last`, prefix, year).Scan(&n)
	return n, err
}

func (p *Postgres) GetJobCard(ctx context.Context, ref string) (*models.JobCard, error) {
	var doc []byte
	if err := p.pool.QueryRow(ctx, `SELECT doc FROM job_cards WHERE ref=$1`, strings.ToUpper(strings.TrimSpace(ref))).Scan(&doc); err != nil {
		return nil, nil
	}
	var j models.JobCard
	if err := json.Unmarshal(doc, &j); err != nil {
		return nil, err
	}
	return &j, nil
}

func (p *Postgres) ListJobCardsByRequester(ctx context.Context, requesterID string) ([]models.JobCard, error) {
	return p.queryJobs(ctx, `SELECT doc FROM job_cards WHERE requester_id=$1 ORDER BY created_at DESC`, requesterID)
}

func (p *Postgres) ListJobCardsByQueue(ctx context.Context, tenantID string, queue models.Queue) ([]models.JobCard, error) {
	return p.queryJobs(ctx,
		`SELECT doc FROM job_cards WHERE queue=$1 AND ($2='' OR tenant_id=$2) ORDER BY created_at DESC`,
		string(queue), tenantID)
}

func (p *Postgres) queryJobs(ctx context.Context, sql string, args ...any) ([]models.JobCard, error) {
	rows, err := p.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.JobCard
	for rows.Next() {
		var doc []byte
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var j models.JobCard
		if err := json.Unmarshal(doc, &j); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateJobCard(ctx context.Context, j *models.JobCard) error {
	j.UpdatedAt = time.Now().UTC()
	doc, _ := json.Marshal(j)
	_, err := p.pool.Exec(ctx,
		`UPDATE job_cards SET queue=$2, status=$3, doc=$4, updated_at=now() WHERE ref=$1`,
		j.Ref, j.Queue, j.Status, doc)
	return err
}

// --- Knowledge Center documents (JSONB aggregate) ---

func (p *Postgres) ListDocuments(ctx context.Context, tenantID string) ([]models.Document, error) {
	rows, err := p.pool.Query(ctx,
		`SELECT doc FROM documents WHERE $1='' OR tenant_id='lgh' OR tenant_id=$1 ORDER BY title`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Document
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		var d models.Document
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (p *Postgres) GetDocument(ctx context.Context, id string) (*models.Document, error) {
	var b []byte
	if err := p.pool.QueryRow(ctx, `SELECT doc FROM documents WHERE id=$1`, id).Scan(&b); err != nil {
		return nil, nil
	}
	var d models.Document
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func (p *Postgres) UpsertDocument(ctx context.Context, d *models.Document) error {
	b, _ := json.Marshal(d)
	_, err := p.pool.Exec(ctx,
		`INSERT INTO documents (id, tenant_id, title, doc) VALUES ($1,$2,$3,$4)
		 ON CONFLICT (id) DO UPDATE SET tenant_id=EXCLUDED.tenant_id, title=EXCLUDED.title, doc=EXCLUDED.doc`,
		d.ID, d.TenantID, d.Title, b)
	return err
}

// --- Announcements (JSONB aggregate) ---

func (p *Postgres) ListAnnouncements(ctx context.Context, tenantID string) ([]models.Announcement, error) {
	rows, err := p.pool.Query(ctx,
		`SELECT doc FROM announcements WHERE $1='' OR tenant_id='lgh' OR tenant_id=$1 ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Announcement
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		var a models.Announcement
		if err := json.Unmarshal(b, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (p *Postgres) GetAnnouncement(ctx context.Context, id string) (*models.Announcement, error) {
	var b []byte
	if err := p.pool.QueryRow(ctx, `SELECT doc FROM announcements WHERE id=$1`, id).Scan(&b); err != nil {
		return nil, nil
	}
	var a models.Announcement
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

func (p *Postgres) CreateAnnouncement(ctx context.Context, a *models.Announcement) (*models.Announcement, error) {
	var id string
	if err := p.pool.QueryRow(ctx, `SELECT 'ann_' || lpad(nextval('ann_seq')::text, 4, '0')`).Scan(&id); err != nil {
		return nil, err
	}
	a.ID = id
	a.CreatedAt = time.Now().UTC()
	b, _ := json.Marshal(a)
	_, err := p.pool.Exec(ctx,
		`INSERT INTO announcements (id, tenant_id, created_at, doc) VALUES ($1,$2,$3,$4)`,
		a.ID, a.TenantID, a.CreatedAt, b)
	if err != nil {
		return nil, err
	}
	out := *a
	return &out, nil
}

func (p *Postgres) UpdateAnnouncement(ctx context.Context, a *models.Announcement) error {
	b, _ := json.Marshal(a)
	_, err := p.pool.Exec(ctx, `UPDATE announcements SET doc=$2 WHERE id=$1`, a.ID, b)
	return err
}

// --- Meetings + Tasks (JSONB aggregate) ---

func (p *Postgres) CreateMeeting(ctx context.Context, m *models.Meeting) (*models.Meeting, error) {
	var id string
	if err := p.pool.QueryRow(ctx, `SELECT 'mtg_' || lpad(nextval('mtg_seq')::text, 4, '0')`).Scan(&id); err != nil {
		return nil, err
	}
	m.ID = id
	m.CreatedAt = time.Now().UTC()
	b, _ := json.Marshal(m)
	if _, err := p.pool.Exec(ctx,
		`INSERT INTO meetings (id, tenant_id, created_at, doc) VALUES ($1,$2,$3,$4)`,
		m.ID, m.TenantID, m.CreatedAt, b); err != nil {
		return nil, err
	}
	out := *m
	return &out, nil
}

func (p *Postgres) GetMeeting(ctx context.Context, id string) (*models.Meeting, error) {
	var b []byte
	if err := p.pool.QueryRow(ctx, `SELECT doc FROM meetings WHERE id=$1`, id).Scan(&b); err != nil {
		return nil, nil
	}
	var m models.Meeting
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (p *Postgres) ListMeetings(ctx context.Context, tenantID string) ([]models.Meeting, error) {
	rows, err := p.pool.Query(ctx, `SELECT doc FROM meetings WHERE ($1='' OR tenant_id=$1) ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Meeting
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		var m models.Meeting
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateMeeting(ctx context.Context, m *models.Meeting) error {
	b, _ := json.Marshal(m)
	_, err := p.pool.Exec(ctx, `UPDATE meetings SET doc=$2 WHERE id=$1`, m.ID, b)
	return err
}

func (p *Postgres) CreateTask(ctx context.Context, t *models.Task) (*models.Task, error) {
	var id string
	if err := p.pool.QueryRow(ctx, `SELECT 'task_' || lpad(nextval('task_seq')::text, 4, '0')`).Scan(&id); err != nil {
		return nil, err
	}
	t.ID = id
	now := time.Now().UTC()
	t.CreatedAt, t.UpdatedAt = now, now
	if t.Status == "" {
		t.Status = models.TaskTodo
	}
	b, _ := json.Marshal(t)
	if _, err := p.pool.Exec(ctx,
		`INSERT INTO tasks (id, tenant_id, status, created_at, doc) VALUES ($1,$2,$3,$4,$5)`,
		t.ID, t.TenantID, t.Status, t.CreatedAt, b); err != nil {
		return nil, err
	}
	out := *t
	return &out, nil
}

func (p *Postgres) GetTask(ctx context.Context, id string) (*models.Task, error) {
	var b []byte
	if err := p.pool.QueryRow(ctx, `SELECT doc FROM tasks WHERE id=$1`, id).Scan(&b); err != nil {
		return nil, nil
	}
	var t models.Task
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (p *Postgres) ListTasks(ctx context.Context, tenantID string) ([]models.Task, error) {
	rows, err := p.pool.Query(ctx, `SELECT doc FROM tasks WHERE ($1='' OR tenant_id=$1) ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Task
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		var t models.Task
		if err := json.Unmarshal(b, &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateTask(ctx context.Context, t *models.Task) error {
	t.UpdatedAt = time.Now().UTC()
	b, _ := json.Marshal(t)
	_, err := p.pool.Exec(ctx, `UPDATE tasks SET status=$2, doc=$3, updated_at=now() WHERE id=$1`, t.ID, t.Status, b)
	return err
}

func (p *Postgres) CreateBotLog(ctx context.Context, l *models.BotConversationLog) (*models.BotConversationLog, error) {
	var id string
	if err := p.pool.QueryRow(ctx, `SELECT 'bot_' || lpad(nextval('bot_seq')::text, 4, '0')`).Scan(&id); err != nil {
		return nil, err
	}
	l.ID = id
	l.CreatedAt = time.Now().UTC()
	b, _ := json.Marshal(l)
	if _, err := p.pool.Exec(ctx,
		`INSERT INTO bot_conversation_log (id, tenant_id, actor_id, created_at, doc) VALUES ($1,$2,$3,$4,$5)`,
		l.ID, l.TenantID, l.ActorID, l.CreatedAt, b); err != nil {
		return nil, err
	}
	out := *l
	return &out, nil
}

func (p *Postgres) ListBotLogs(ctx context.Context, tenantID string, limit int) ([]models.BotConversationLog, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx,
		`SELECT doc FROM bot_conversation_log WHERE ($1='' OR tenant_id=$1) ORDER BY created_at DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.BotConversationLog
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		var l models.BotConversationLog
		if err := json.Unmarshal(b, &l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (p *Postgres) RecentAudit(ctx context.Context, tenantID string, limit int) ([]models.AuditEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx,
		`SELECT id, tenant_id, actor_id, actor_role, action, target, meta, created_at
		   FROM audit_log
		  WHERE ($1 = '' OR tenant_id = $1)
		  ORDER BY created_at DESC
		  LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.AuditEntry
	for rows.Next() {
		var e models.AuditEntry
		var meta []byte
		if err := rows.Scan(&e.ID, &e.TenantID, &e.ActorID, &e.ActorRole, &e.Action, &e.Target, &meta, &e.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(meta, &e.Meta)
		out = append(out, e)
	}
	return out, rows.Err()
}
