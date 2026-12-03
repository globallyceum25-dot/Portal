package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"lyceumconnect/backend/internal/models"
)

// Memory is a zero-dependency Store used when DATABASE_URL is unset, so the
// backend spine runs and is demonstrable without a Postgres instance.
type Memory struct {
	mu       sync.RWMutex
	users    map[string]*models.User    // keyed by id
	roles    map[string]*models.RoleDef // keyed by id
	tenants  map[string]models.Tenant   // keyed by id
	idents   map[string]string          // provider+"\x00"+subject → user id
	audits   []models.AuditEntry
	services map[string]models.Service       // keyed by service id
	jobs     map[string]*models.JobCard      // keyed by ref
	docs     map[string]*models.Document     // keyed by id
	anns     map[string]*models.Announcement // keyed by id
	meetings map[string]*models.Meeting      // keyed by id
	tasks    map[string]*models.Task         // keyed by id
	botLogs  []models.BotConversationLog
	refSeq   int
	annSeq   int
	mtgSeq   int
	taskSeq  int
	botSeq   int
}

func NewMemory() *Memory {
	m := &Memory{
		users:    make(map[string]*models.User),
		roles:    make(map[string]*models.RoleDef),
		idents:   make(map[string]string),
		tenants:  map[string]models.Tenant{models.GroupTenantID: {ID: models.GroupTenantID, Name: "Lyceum Global Holdings", Slug: models.GroupTenantID}},
		services: make(map[string]models.Service),
		jobs:     make(map[string]*models.JobCard),
		docs:     make(map[string]*models.Document),
		anns:     make(map[string]*models.Announcement),
		meetings: make(map[string]*models.Meeting),
		tasks:    make(map[string]*models.Task),
	}
	for _, s := range seedServices() {
		m.services[s.ID] = s
	}
	return m
}

// seedServices is the service catalog configuration (which services exist and
// how each routes: LGH IT review, approval gate, SLA). It is reference data the
// request workflow needs, not sample records. In production this comes from the
// admin-managed catalog.
func seedServices() []models.Service {
	return []models.Service{
		{ID: "it-support", TenantID: "lgh", Name: "IT Support", Category: "IT Support", Department: "IT", SLAHours: 8, LGHITReviewRequired: true},
		{ID: "email-account", TenantID: "lgh", Name: "Email Account", Category: "Email Accounts", Department: "IT", SLAHours: 24, LGHITReviewRequired: true},
		{ID: "new-website", TenantID: "lgh", Name: "New Website / App Build", Category: "Websites & Applications Development", Department: "IT", SLAHours: 72, LGHITReviewRequired: true, ApprovalRequired: true},
		{ID: "vehicle-booking", TenantID: "lgh", Name: "Company Vehicle Booking", Category: "Facility", Department: "Facility", SLAHours: 24},
		{ID: "leave-request", TenantID: "lgh", Name: "Leave Request", Category: "HR", Department: "Human Resources", SLAHours: 48, ApprovalRequired: true},
	}
}

func (m *Memory) Kind() string                   { return "memory" }
func (m *Memory) Ping(ctx context.Context) error { return nil }
func (m *Memory) Close()                         {}

func copyUser(u *models.User) *models.User {
	cp := *u
	cp.RoleIDs = append([]string(nil), u.RoleIDs...)
	return &cp
}

func copyRole(r *models.RoleDef) *models.RoleDef {
	cp := *r
	cp.Grants = append([]models.Grant(nil), r.Grants...)
	return &cp
}

func (m *Memory) GetUser(_ context.Context, id string) (*models.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if u, ok := m.users[id]; ok {
		return copyUser(u), nil
	}
	return nil, nil
}

func (m *Memory) GetUserByEmail(_ context.Context, email string) (*models.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, u := range m.users {
		if strings.EqualFold(u.Email, strings.TrimSpace(email)) {
			return copyUser(u), nil
		}
	}
	return nil, nil
}

func (m *Memory) CreateUser(_ context.Context, u *models.User) (*models.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.users {
		if strings.EqualFold(x.Email, strings.TrimSpace(u.Email)) {
			return nil, ErrConflict
		}
	}
	cp := copyUser(u)
	cp.ID = "usr_" + randID()
	cp.CreatedAt = time.Now().UTC()
	cp.UpdatedAt = cp.CreatedAt
	m.users[cp.ID] = cp
	return copyUser(cp), nil
}

func (m *Memory) UpdateUser(_ context.Context, u *models.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[u.ID]; !ok {
		return fmt.Errorf("no user %s", u.ID)
	}
	cp := copyUser(u)
	cp.UpdatedAt = time.Now().UTC()
	m.users[u.ID] = cp
	return nil
}

func (m *Memory) DeleteUser(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.users, id)
	return nil
}

func (m *Memory) ListUsers(_ context.Context, f UserFilter) ([]models.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.User
	for _, u := range m.users {
		if f.Status != "" && u.Status != f.Status {
			continue
		}
		if f.TenantID != "" && u.TenantID != f.TenantID && u.RequestedTenantID != f.TenantID {
			continue
		}
		if f.RoleID != "" && !models.Contains(u.RoleIDs, f.RoleID) {
			continue
		}
		out = append(out, *copyUser(u))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func identKey(provider, subject string) string { return provider + "\x00" + subject }

func (m *Memory) GetUserByIdentity(_ context.Context, provider, subject string) (*models.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if id, ok := m.idents[identKey(provider, subject)]; ok {
		if u, ok := m.users[id]; ok {
			return copyUser(u), nil
		}
	}
	return nil, nil
}

func (m *Memory) IdentityOf(_ context.Context, userID, provider string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for k, id := range m.idents {
		if id == userID && strings.HasPrefix(k, provider+"\x00") {
			return strings.TrimPrefix(k, provider+"\x00"), nil
		}
	}
	return "", nil
}

func (m *Memory) LinkIdentity(_ context.Context, userID, provider, subject string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.idents[identKey(provider, subject)]; ok {
		if id == userID {
			return nil
		}
		return ErrConflict
	}
	for k, id := range m.idents {
		if id == userID && strings.HasPrefix(k, provider+"\x00") {
			return ErrConflict
		}
	}
	m.idents[identKey(provider, subject)] = userID
	return nil
}

func (m *Memory) ListRoles(_ context.Context) ([]models.RoleDef, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]models.RoleDef, 0, len(m.roles))
	for _, r := range m.roles {
		out = append(out, *copyRole(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) GetRole(_ context.Context, id string) (*models.RoleDef, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if r, ok := m.roles[id]; ok {
		return copyRole(r), nil
	}
	return nil, nil
}

func (m *Memory) CreateRole(_ context.Context, r *models.RoleDef) (*models.RoleDef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := copyRole(r)
	if cp.ID == "" {
		cp.ID = "rol_" + randID()
	}
	if _, exists := m.roles[cp.ID]; exists || m.roleNameTaken(cp) {
		return nil, ErrConflict
	}
	cp.CreatedAt = time.Now().UTC()
	cp.UpdatedAt = cp.CreatedAt
	m.roles[cp.ID] = cp
	return copyRole(cp), nil
}

func (m *Memory) UpdateRole(_ context.Context, r *models.RoleDef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.roles[r.ID]; !ok {
		return fmt.Errorf("no role %s", r.ID)
	}
	if m.roleNameTaken(r) {
		return ErrConflict
	}
	cp := copyRole(r)
	cp.UpdatedAt = time.Now().UTC()
	m.roles[r.ID] = cp
	return nil
}

// roleNameTaken mirrors the Postgres unique index: names are unique per company.
func (m *Memory) roleNameTaken(r *models.RoleDef) bool {
	for _, x := range m.roles {
		if x.ID != r.ID && x.TenantID == r.TenantID && strings.EqualFold(x.Name, r.Name) {
			return true
		}
	}
	return false
}

func (m *Memory) DeleteRole(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.roles, id)
	return nil
}

func (m *Memory) ListTenants(_ context.Context) ([]models.Tenant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]models.Tenant, 0, len(m.tenants))
	for _, t := range m.tenants {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) GetTenant(_ context.Context, id string) (*models.Tenant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if t, ok := m.tenants[id]; ok {
		return &t, nil
	}
	return nil, nil
}

func (m *Memory) CreateTenant(_ context.Context, t *models.Tenant) (*models.Tenant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tenants[t.ID]; ok {
		return nil, ErrConflict
	}
	for _, x := range m.tenants {
		if strings.EqualFold(x.Slug, t.Slug) {
			return nil, ErrConflict
		}
	}
	m.tenants[t.ID] = *t
	cp := *t
	return &cp, nil
}

func (m *Memory) CreateAudit(_ context.Context, e models.AuditEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.ID == "" {
		e.ID = "aud_" + randID()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	m.audits = append(m.audits, e)
	return nil
}

func (m *Memory) RecentAudit(_ context.Context, tenantID string, limit int) ([]models.AuditEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.AuditEntry
	for _, a := range m.audits {
		if tenantID == "" || a.TenantID == tenantID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) ListServices(_ context.Context, tenantID string) ([]models.Service, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.Service
	for _, s := range m.services {
		if s.TenantID == "lgh" || s.TenantID == tenantID {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) GetService(_ context.Context, id string) (*models.Service, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if s, ok := m.services[id]; ok {
		cp := s
		return &cp, nil
	}
	return nil, nil
}

func (m *Memory) CreateJobCard(_ context.Context, j *models.JobCard) (*models.JobCard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refSeq++
	j.Ref = fmt.Sprintf("REQ-%d-%04d", time.Now().Year(), m.refSeq)
	if j.CreatedAt.IsZero() {
		j.CreatedAt = time.Now().UTC()
	}
	j.UpdatedAt = j.CreatedAt
	cp := *j
	m.jobs[j.Ref] = &cp
	out := *j
	return &out, nil
}

func (m *Memory) GetJobCard(_ context.Context, ref string) (*models.JobCard, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if j, ok := m.jobs[ref]; ok {
		cp := *j
		return &cp, nil
	}
	return nil, nil
}

func (m *Memory) ListJobCardsByRequester(_ context.Context, requesterID string) ([]models.JobCard, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.JobCard
	for _, j := range m.jobs {
		if j.RequesterID == requesterID {
			out = append(out, *j)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) ListJobCardsByQueue(_ context.Context, tenantID string, queue models.Queue) ([]models.JobCard, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.JobCard
	for _, j := range m.jobs {
		if j.Queue == queue && (tenantID == "" || j.TenantID == tenantID) {
			out = append(out, *j)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) UpdateJobCard(_ context.Context, j *models.JobCard) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.jobs[j.Ref]; !ok {
		return fmt.Errorf("job card %s not found", j.Ref)
	}
	cp := *j
	m.jobs[j.Ref] = &cp
	return nil
}

// --- Knowledge Center documents ---

func (m *Memory) ListDocuments(_ context.Context, tenantID string) ([]models.Document, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.Document
	for _, d := range m.docs {
		if tenantID == "" || d.TenantID == models.GroupTenantID || d.TenantID == tenantID {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

func (m *Memory) GetDocument(_ context.Context, id string) (*models.Document, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if d, ok := m.docs[id]; ok {
		cp := *d
		return &cp, nil
	}
	return nil, nil
}

func (m *Memory) UpsertDocument(_ context.Context, d *models.Document) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *d
	m.docs[d.ID] = &cp
	return nil
}

// --- Announcements ---

func (m *Memory) ListAnnouncements(_ context.Context, tenantID string) ([]models.Announcement, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.Announcement
	for _, a := range m.anns {
		if tenantID == "" || a.TenantID == models.GroupTenantID || a.TenantID == tenantID {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) GetAnnouncement(_ context.Context, id string) (*models.Announcement, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if a, ok := m.anns[id]; ok {
		cp := *a
		return &cp, nil
	}
	return nil, nil
}

func (m *Memory) CreateAnnouncement(_ context.Context, a *models.Announcement) (*models.Announcement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.annSeq++
	a.ID = fmt.Sprintf("ann_%04d", m.annSeq)
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	cp := *a
	m.anns[a.ID] = &cp
	out := *a
	return &out, nil
}

func (m *Memory) UpdateAnnouncement(_ context.Context, a *models.Announcement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.anns[a.ID]; !ok {
		return fmt.Errorf("announcement %s not found", a.ID)
	}
	cp := *a
	m.anns[a.ID] = &cp
	return nil
}

// --- Meetings + Tasks (spec §5) ---

func (m *Memory) CreateMeeting(_ context.Context, mt *models.Meeting) (*models.Meeting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mtgSeq++
	mt.ID = fmt.Sprintf("mtg_%04d", m.mtgSeq)
	if mt.CreatedAt.IsZero() {
		mt.CreatedAt = time.Now().UTC()
	}
	cp := *mt
	m.meetings[mt.ID] = &cp
	out := *mt
	return &out, nil
}

func (m *Memory) GetMeeting(_ context.Context, id string) (*models.Meeting, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if mt, ok := m.meetings[id]; ok {
		cp := *mt
		return &cp, nil
	}
	return nil, nil
}

func (m *Memory) ListMeetings(_ context.Context, tenantID string) ([]models.Meeting, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.Meeting
	for _, mt := range m.meetings {
		if tenantID == "" || mt.TenantID == tenantID {
			out = append(out, *mt)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) UpdateMeeting(_ context.Context, mt *models.Meeting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.meetings[mt.ID]; !ok {
		return fmt.Errorf("meeting %s not found", mt.ID)
	}
	cp := *mt
	m.meetings[mt.ID] = &cp
	return nil
}

func (m *Memory) CreateTask(_ context.Context, t *models.Task) (*models.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.taskSeq++
	t.ID = fmt.Sprintf("task_%04d", m.taskSeq)
	now := time.Now().UTC()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	if t.Status == "" {
		t.Status = models.TaskTodo
	}
	cp := *t
	m.tasks[t.ID] = &cp
	out := *t
	return &out, nil
}

func (m *Memory) GetTask(_ context.Context, id string) (*models.Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if t, ok := m.tasks[id]; ok {
		cp := *t
		return &cp, nil
	}
	return nil, nil
}

func (m *Memory) ListTasks(_ context.Context, tenantID string) ([]models.Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.Task
	for _, t := range m.tasks {
		if tenantID == "" || t.TenantID == tenantID {
			out = append(out, *t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) UpdateTask(_ context.Context, t *models.Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tasks[t.ID]; !ok {
		return fmt.Errorf("task %s not found", t.ID)
	}
	t.UpdatedAt = time.Now().UTC()
	cp := *t
	m.tasks[t.ID] = &cp
	return nil
}

// --- Portal Bot conversation logs (spec §13.5) ---

func (m *Memory) CreateBotLog(_ context.Context, l *models.BotConversationLog) (*models.BotConversationLog, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.botSeq++
	l.ID = fmt.Sprintf("bot_%04d", m.botSeq)
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	m.botLogs = append(m.botLogs, *l)
	out := *l
	return &out, nil
}

func (m *Memory) ListBotLogs(_ context.Context, tenantID string, limit int) ([]models.BotConversationLog, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.BotConversationLog
	for _, l := range m.botLogs {
		if tenantID == "" || l.TenantID == tenantID {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func randID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
