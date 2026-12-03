package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/audit"
	"lyceumconnect/backend/internal/httpx"
	"lyceumconnect/backend/internal/knowledge"
	"lyceumconnect/backend/internal/middleware"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/notify"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// contentAPI serves the Knowledge Center and Announcements (spec §4, §7).
type contentAPI struct {
	store    store.Store
	syncer   *knowledge.Syncer
	notifier *notify.Notifier
}

// --- Knowledge Center ---

func docTarget(d *models.Document) rbac.Target { return rbac.Target{TenantID: d.TenantID} }

func (a *contentAPI) listDocuments(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	u := p.User
	tenant, _ := p.TenantFilter(rbac.ModKnowledge, rbac.ActionView)
	docs, err := a.store.ListDocuments(c.Request().Context(), tenant)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not load documents")
	}
	now := time.Now()
	out := make([]map[string]any, 0, len(docs))
	for i := range docs {
		d := docs[i]
		if !p.CanOn(rbac.ModKnowledge, rbac.ActionView, docTarget(&d)) {
			continue
		}
		expiring, expired := false, false
		if d.ExpiresAt != nil {
			expired = d.ExpiresAt.Before(now)
			expiring = !expired && d.ExpiresAt.Before(now.Add(30*24*time.Hour))
		}
		out = append(out, map[string]any{
			"id": d.ID, "title": d.Title, "doc_type": d.DocType, "company": d.Company,
			"tags": d.Tags, "version": d.Version, "url": d.URL, "source": d.Source,
			"expires_at": d.ExpiresAt, "expiring": expiring, "expired": expired,
			"versions": d.Versions, "updated_at": d.UpdatedAt,
			"read": models.Contains(d.ReadBy, u.ID),
		})
	}
	return httpx.OK(c, map[string]any{"documents": out})
}

func (a *contentAPI) confirmRead(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	u := p.User
	d, err := a.store.GetDocument(c.Request().Context(), c.Param("id"))
	if err != nil || d == nil || !p.CanOn(rbac.ModKnowledge, rbac.ActionView, docTarget(d)) {
		return httpx.Err(c, http.StatusNotFound, "no such document")
	}
	if !models.Contains(d.ReadBy, u.ID) {
		d.ReadBy = append(d.ReadBy, u.ID)
		if err := a.store.UpsertDocument(c.Request().Context(), d); err != nil {
			return httpx.Err(c, http.StatusInternalServerError, "could not record read")
		}
		_ = audit.Record(c.Request().Context(), a.store, u, "document.read_confirmed", "document:"+d.ID, nil)
	}
	return httpx.OK(c, map[string]any{"read": true})
}

// syncNow triggers an on-demand OneDrive sync (admin only).
func (a *contentAPI) syncNow(c echo.Context) error {
	n, err := a.syncer.Sync(c.Request().Context())
	if err != nil {
		return httpx.Err(c, http.StatusBadGateway, "sync failed: "+err.Error())
	}
	u, _ := middleware.CurrentUser(c)
	_ = audit.Record(c.Request().Context(), a.store, u, "knowledge.sync", "", map[string]any{"count": n})
	return httpx.OK(c, map[string]any{"synced": n})
}

// --- Announcements ---

// visibleAnnouncement: the reader needs announcements.view over the owning
// company (group-wide notices are readable by everyone). A department notice
// is additionally addressed only to that department, so it is shown to its
// members, its author, and people who may edit that company's announcements.
func visibleAnnouncement(p rbac.Principal, an *models.Announcement) bool {
	if !p.CanOn(rbac.ModAnnounce, rbac.ActionView, rbac.Target{TenantID: an.TenantID, OwnerIDs: []string{an.AuthorID}}) {
		return false
	}
	if an.Scope != "department" || an.Department == "" {
		return true
	}
	return an.AuthorID == p.User.ID ||
		(an.TenantID == p.User.TenantID && strings.EqualFold(an.Department, p.User.Department)) ||
		p.CanOn(rbac.ModAnnounce, rbac.ActionUpdate, rbac.Target{TenantID: an.TenantID, Department: an.Department})
}

func (a *contentAPI) listAnnouncements(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	u := p.User
	tenant, _ := p.TenantFilter(rbac.ModAnnounce, rbac.ActionView)
	anns, err := a.store.ListAnnouncements(c.Request().Context(), tenant)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not load announcements")
	}
	out := make([]map[string]any, 0, len(anns))
	for i := range anns {
		an := anns[i]
		if !visibleAnnouncement(p, &an) {
			continue
		}
		out = append(out, map[string]any{
			"id": an.ID, "scope": an.Scope, "department": an.Department, "title": an.Title,
			"body": an.Body, "category": an.Category, "priority": an.Priority,
			"author_name": an.AuthorName, "created_at": an.CreatedAt,
			"read": models.Contains(an.ReadBy, u.ID),
		})
	}
	return httpx.OK(c, map[string]any{"announcements": out})
}

type publishReq struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	Category   string `json:"category"`
	Priority   string `json:"priority"`
	Scope      string `json:"scope"`
	Department string `json:"department"`
}

// publish creates an announcement and fans it out. Needs announcements.create;
// the scope held decides the audience: department, company or the whole group.
func (a *contentAPI) publish(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	u := p.User
	var r publishReq
	if err := c.Bind(&r); err != nil || r.Title == "" {
		return httpx.Err(c, http.StatusBadRequest, "title is required")
	}
	scope := r.Scope
	if scope == "" {
		scope = "company"
	}
	tenant, dept := u.TenantID, strings.TrimSpace(r.Department)
	held := p.Scope(rbac.ModAnnounce, rbac.ActionCreate)
	switch scope {
	case "group":
		if held < rbac.ScopeGroup {
			return httpx.Err(c, http.StatusForbidden, "you can't publish group-wide announcements")
		}
		tenant, dept = models.GroupTenantID, ""
	case "company":
		if held < rbac.ScopeCompany {
			return httpx.Err(c, http.StatusForbidden, "you can only publish to your department")
		}
		dept = ""
	case "department":
		if dept == "" {
			dept = u.Department
		}
		if !p.CanOn(rbac.ModAnnounce, rbac.ActionCreate, rbac.Target{TenantID: tenant, Department: dept}) {
			return httpx.Err(c, http.StatusForbidden, "you can't publish to that department")
		}
	default:
		return httpx.Err(c, http.StatusBadRequest, "scope must be department, company or group")
	}
	priority := r.Priority
	if priority == "" {
		priority = "Normal"
	}
	an, err := a.store.CreateAnnouncement(c.Request().Context(), &models.Announcement{
		TenantID: tenant, Scope: scope, Department: dept, Title: r.Title, Body: r.Body,
		Category: r.Category, Priority: priority, AuthorID: u.ID, AuthorName: u.Name,
	})
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not publish")
	}
	_ = audit.Record(c.Request().Context(), a.store, u, "announcement.published", "announcement:"+an.ID, map[string]any{"priority": priority, "scope": scope})

	// Fan out. Urgent overrides the digest and sends immediately (spec §7);
	// here every publish notifies immediately across channels.
	a.notifier.Notify(c.Request().Context(), notify.Event{
		JobRef: an.ID, Kind: "announcement:" + priority, Recipient: "#announcements",
		Message: "[" + priority + "] " + an.Title,
	})
	return c.JSON(http.StatusCreated, an)
}

func (a *contentAPI) markAnnouncementRead(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	u := p.User
	an, err := a.store.GetAnnouncement(c.Request().Context(), c.Param("id"))
	if err != nil || an == nil || !visibleAnnouncement(p, an) {
		return httpx.Err(c, http.StatusNotFound, "no such announcement")
	}
	if !models.Contains(an.ReadBy, u.ID) {
		an.ReadBy = append(an.ReadBy, u.ID)
		if err := a.store.UpdateAnnouncement(c.Request().Context(), an); err != nil {
			return httpx.Err(c, http.StatusInternalServerError, "could not record read")
		}
	}
	return httpx.OK(c, map[string]any{"read": true})
}
