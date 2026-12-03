// Package server wires the API Gateway: middleware chain, routes, and the
// public/protected boundary. This is the composition root for Phase 0.
package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
	xrate "golang.org/x/time/rate"

	"lyceumconnect/backend/internal/access"
	"lyceumconnect/backend/internal/analytics"
	"lyceumconnect/backend/internal/auth"
	"lyceumconnect/backend/internal/bot"
	"lyceumconnect/backend/internal/catalog"
	"lyceumconnect/backend/internal/config"
	"lyceumconnect/backend/internal/directory"
	"lyceumconnect/backend/internal/httpx"
	"lyceumconnect/backend/internal/knowledge"
	"lyceumconnect/backend/internal/lifecycle"
	"lyceumconnect/backend/internal/meetingai"
	"lyceumconnect/backend/internal/middleware"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/notify"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/slack"
	"lyceumconnect/backend/internal/store"
)

// New builds the API. acc must already have its built-in roles ensured
// (access.Service.EnsureSystemRoles).
func New(cfg config.Config, s store.Store, acc *access.Service) *echo.Echo {
	e := echo.New()
	e.HideBanner = true

	// --- Gateway cross-cutting layers (applied to every request) ---
	e.Use(echomw.RequestID())
	e.Use(echomw.Logger())
	e.Use(echomw.Recover())
	corsCfg := echomw.CORSConfig{
		// ALLOWED_ORIGIN may be a comma-separated list (e.g. the preview server
		// plus a live-server dev port).
		AllowOrigins: splitOrigins(cfg.AllowedOrigin),
		AllowHeaders: []string{echo.HeaderAuthorization, echo.HeaderContentType},
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
	}
	// In dev mode the static frontend is served by live-server, which floats to a
	// random localhost port when its default is busy. Rather than pin the port,
	// accept any localhost/127.0.0.1 origin — scoped to dev only, mirroring the
	// dev-login gate. Production keeps the strict ALLOWED_ORIGIN allowlist.
	if cfg.DevAuth {
		corsCfg.AllowOriginFunc = func(origin string) (bool, error) {
			return isLocalhostOrigin(origin), nil
		}
	}
	e.Use(echomw.CORSWithConfig(corsCfg))
	// Rate limiting per client IP (spec §13.3). In-memory store for Phase 0.
	perSecond := cfg.RateLimit
	if perSecond <= 0 {
		perSecond = 20
	}
	e.Use(echomw.RateLimiter(echomw.NewRateLimiterMemoryStore(xrate.Limit(perSecond))))

	authH := auth.NewHandler(cfg, s, acc)

	// --- Public routes ---
	e.GET("/healthz", health(s, cfg.DevAuth))
	// Same check under /api, for deployments that route only /api/* to the
	// backend (portal.lgh.lk/api).
	e.GET("/api/healthz", health(s, cfg.DevAuth))

	api := e.Group("/api")
	api.GET("/auth/login", authH.Login)
	api.GET("/auth/callback", authH.Callback)
	api.POST("/auth/supabase", authH.SupabaseLogin)
	if cfg.DevAuth {
		api.POST("/auth/dev-login", authH.DevLogin)
	}

	// --- Signed in (any account status) ---
	// A pending account can see its own status and say which company it wants
	// to join; nothing else.
	signedIn := api.Group("", middleware.Auth(cfg.JWTSecret, acc.Principal))
	accAPI := &accessAPI{acc: acc, store: s}
	signedIn.GET("/me", accAPI.me)
	signedIn.POST("/me/access-request", accAPI.requestAccess)
	signedIn.GET("/companies", accAPI.listCompanies)

	// --- Approved, active accounts only. Every route names its permission;
	// handlers then apply its scope to the specific records (deny by default).
	secure := signedIn.Group("", middleware.RequireActive())
	need := middleware.Require

	// Slack Integration Hub (spec §6): owns Slack delivery via the notifier's
	// extra channel, and exposes the inbound interactions endpoint.
	hub := slack.NewHub(slack.Pick(cfg.Slack))
	notifier := notify.Default(slackChannel{hub: hub})

	// Service Request lifecycle (spec §3).
	lc := lifecycle.New(s, notifier)
	if loc, err := time.LoadLocation(cfg.RefTimezone); err == nil {
		lc.SetRefTimezone(loc)
	}
	reqs := &requestsAPI{store: s, lc: lc}
	secure.GET("/services", reqs.listServices, need(rbac.ModCatalog, rbac.ActionView))

	// Service catalog, request forms, attachments, approvals inbox.
	cat := &catalogAPI{cat: catalog.New(s), store: s, blobs: pickBlobs(cfg, s)}
	secure.GET("/catalog", cat.browse, need(rbac.ModCatalog, rbac.ActionView))
	secure.GET("/catalog/services/:id", cat.offering, need(rbac.ModCatalog, rbac.ActionView))
	secure.GET("/catalog/field-types", cat.fieldTypes, need(rbac.ModCatalog, rbac.ActionView))
	secure.POST("/uploads", cat.upload, need(rbac.ModRequests, rbac.ActionCreate), echomw.BodyLimit("26M"))
	secure.GET("/requests/:ref/files/:id", cat.download, need(rbac.ModRequests, rbac.ActionView))
	secure.GET("/approvals", cat.approvals)
	secure.POST("/requests", reqs.submit, need(rbac.ModRequests, rbac.ActionCreate))
	secure.GET("/requests", reqs.myRequests, need(rbac.ModRequests, rbac.ActionView))
	secure.GET("/requests/:ref", reqs.getRequest, need(rbac.ModRequests, rbac.ActionView))
	// Approve: who may decide is set per step by the service's approval chain
	// (line manager / role / named person), checked in the lifecycle.
	secure.POST("/requests/:ref/approve", reqs.approve)
	secure.POST("/requests/:ref/acknowledge", reqs.acknowledge, need(rbac.ModRequests, rbac.ActionFulfil))
	secure.POST("/requests/:ref/start", reqs.start, need(rbac.ModRequests, rbac.ActionFulfil))
	secure.POST("/requests/:ref/forward", reqs.forward, need(rbac.ModRequests, rbac.ActionReview))
	secure.POST("/requests/:ref/reject", reqs.reject, need(rbac.ModRequests, rbac.ActionReview))
	secure.POST("/requests/:ref/complete", reqs.complete, need(rbac.ModRequests, rbac.ActionFulfil))
	secure.POST("/requests/:ref/csat", reqs.csat, need(rbac.ModRequests, rbac.ActionView))
	secure.GET("/queues/:queue", reqs.queue, need(rbac.ModRequests, rbac.ActionView))

	// Knowledge Center + Announcements (spec §4, §7).
	content := &contentAPI{store: s, syncer: knowledge.NewSyncer(knowledge.EmptySource{}, s), notifier: notifier}
	secure.GET("/documents", content.listDocuments, need(rbac.ModKnowledge, rbac.ActionView))
	secure.POST("/documents/:id/read", content.confirmRead, need(rbac.ModKnowledge, rbac.ActionView))
	secure.GET("/announcements", content.listAnnouncements, need(rbac.ModAnnounce, rbac.ActionView))
	secure.POST("/announcements", content.publish, need(rbac.ModAnnounce, rbac.ActionCreate))
	secure.POST("/announcements/:id/read", content.markAnnouncementRead, need(rbac.ModAnnounce, rbac.ActionView))

	// Meeting transcription → Tasks pipeline + Task Manager (spec §5).
	meetings := &meetingsAPI{store: s, pipeline: meetingai.NewPipeline(s, meetingai.Pick(cfg))}
	secure.POST("/meetings", meetings.ingest, need(rbac.ModMeetings, rbac.ActionCreate))
	secure.GET("/meetings", meetings.listMeetings, need(rbac.ModMeetings, rbac.ActionView))
	secure.GET("/meetings/:id", meetings.getMeeting, need(rbac.ModMeetings, rbac.ActionView))
	secure.GET("/tasks", meetings.listTasks, need(rbac.ModTasks, rbac.ActionView))
	secure.POST("/tasks", meetings.createTask, need(rbac.ModTasks, rbac.ActionCreate))
	secure.PATCH("/tasks/:id", meetings.updateTask, need(rbac.ModTasks, rbac.ActionUpdate))

	// Employee Directory (spec §"Employee Directory"). Read-only roster.
	// Empty until an HRIS/Entra roster sync is configured (no sample roster).
	dirH := &directoryAPI{dir: directory.New(nil)}
	secure.GET("/directory", dirH.list, need(rbac.ModDirectory, rbac.ActionView))
	secure.GET("/directory/:id", dirH.get, need(rbac.ModDirectory, rbac.ActionView))

	// Portal Bot — grounded, tool-calling assistant (spec §13.5). Its tools
	// only ever read what the caller's permissions allow.
	botH := &botAPI{store: s, assistant: bot.New(s, bot.Pick(cfg))}
	secure.POST("/bot/ask", botH.ask, need(rbac.ModAssistant, rbac.ActionView))

	// Slack Integration Hub (spec §6). Inbound interactions are server-to-server
	// from Slack: signature-verified, and performed as the Slack user's own
	// portal account (see slack.go).
	slackH := &slackAPI{cfg: cfg.Slack, devAuth: cfg.DevAuth, hub: hub, lc: lc, acc: acc}
	e.POST("/api/slack/interactions", slackH.interactions)

	// Dashboards & Reporting (spec §13.6). Scope comes from the permission.
	reportsH := &reportsAPI{store: s, builder: analytics.NewBuilder(s), narrator: analytics.Pick(cfg)}
	secure.GET("/reports/overview", reportsH.overview, need(rbac.ModReports, rbac.ActionView))
	secure.GET("/reports/insights", reportsH.insights, need(rbac.ModReports, rbac.ActionView))
	secure.POST("/reports/ask", reportsH.ask, need(rbac.ModReports, rbac.ActionView))

	// --- Administration ---
	admin := secure.Group("/admin")
	// Accounts: approval queue, roles, suspension, access review.
	admin.GET("/users", accAPI.listUsers, need(rbac.ModUsers, rbac.ActionView))
	admin.POST("/users", accAPI.invite, need(rbac.ModUsers, rbac.ActionCreate))
	admin.GET("/users/:id", accAPI.getUser, need(rbac.ModUsers, rbac.ActionView))
	admin.DELETE("/users/:id", accAPI.deleteUser, need(rbac.ModUsers, rbac.ActionDelete))
	admin.POST("/users/:id/approve", accAPI.approve, need(rbac.ModUsers, rbac.ActionApprove))
	admin.POST("/users/:id/reject", accAPI.reject, need(rbac.ModUsers, rbac.ActionApprove))
	admin.POST("/users/:id/suspend", accAPI.suspend, need(rbac.ModUsers, rbac.ActionUpdate))
	admin.POST("/users/:id/reactivate", accAPI.reactivate, need(rbac.ModUsers, rbac.ActionUpdate))
	admin.PUT("/users/:id/access", accAPI.setAccess, need(rbac.ModUsers, rbac.ActionUpdate))
	admin.GET("/access-review", accAPI.accessReview, need(rbac.ModUsers, rbac.ActionView))
	// Roles and the permission catalog.
	admin.GET("/permissions", accAPI.catalog, need(rbac.ModRoles, rbac.ActionView))
	admin.GET("/roles", accAPI.listRoles, need(rbac.ModRoles, rbac.ActionView))
	admin.POST("/roles", accAPI.createRole, need(rbac.ModRoles, rbac.ActionCreate))
	admin.GET("/roles/:id", accAPI.getRole, need(rbac.ModRoles, rbac.ActionView))
	admin.PUT("/roles/:id", accAPI.updateRole, need(rbac.ModRoles, rbac.ActionUpdate))
	admin.DELETE("/roles/:id", accAPI.deleteRole, need(rbac.ModRoles, rbac.ActionDelete))
	// Companies.
	admin.POST("/companies", accAPI.createCompany, need(rbac.ModCompanies, rbac.ActionCreate))
	// Service catalog management (scope per service is checked inside).
	admin.GET("/catalog/services", cat.adminList, need(rbac.ModCatalog, rbac.ActionView))
	admin.POST("/catalog/services", cat.adminCreate, need(rbac.ModCatalog, rbac.ActionCreate))
	admin.GET("/catalog/services/:id", cat.adminGet, need(rbac.ModCatalog, rbac.ActionView))
	admin.PUT("/catalog/services/:id", cat.adminUpdate, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.DELETE("/catalog/services/:id", cat.adminDelete, need(rbac.ModCatalog, rbac.ActionDelete))
	admin.PUT("/catalog/services/:id/form", cat.adminSaveForm, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.DELETE("/catalog/services/:id/form", cat.adminDiscardDraft, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.GET("/catalog/services/:id/versions/:version", cat.adminVersion, need(rbac.ModCatalog, rbac.ActionView))
	admin.POST("/catalog/services/:id/publish", cat.adminPublish, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.POST("/catalog/services/:id/retire", cat.adminStatus(models.ServiceRetired), need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.POST("/catalog/services/:id/restore", cat.adminStatus(models.ServicePublished), need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.POST("/catalog/services/:id/hide", cat.adminHidden(true), need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.POST("/catalog/services/:id/show", cat.adminHidden(false), need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.POST("/catalog/services/:id/visibility", cat.serviceVisibility, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.POST("/catalog/categories/:id/visibility", cat.categoryVisibility, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.POST("/catalog/categories", cat.adminSaveCategory, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.PUT("/catalog/categories/:id", cat.adminSaveCategory, need(rbac.ModCatalog, rbac.ActionUpdate))
	admin.DELETE("/catalog/categories/:id", cat.adminDeleteCategory, need(rbac.ModCatalog, rbac.ActionDelete))
	// Audit and integrations.
	admin.GET("/audit", listAudit(s), need(rbac.ModAudit, rbac.ActionView))
	admin.GET("/bot/logs", func(c echo.Context) error {
		p, _ := middleware.CurrentPrincipal(c)
		tenant, _ := p.TenantFilter(rbac.ModAudit, rbac.ActionView)
		logs, err := s.ListBotLogs(c.Request().Context(), tenant, 50)
		if err != nil {
			return httpx.Err(c, http.StatusInternalServerError, "could not read bot logs")
		}
		return httpx.OK(c, map[string]any{"logs": logs})
	}, need(rbac.ModAudit, rbac.ActionView))
	admin.POST("/kb/sync", content.syncNow, need(rbac.ModIntegrations, rbac.ActionUpdate))
	admin.GET("/slack/hub", slackH.hubStatus, need(rbac.ModIntegrations, rbac.ActionView))

	return e
}

// isLocalhostOrigin reports whether an Origin header points at the local machine
// on any port — used to relax CORS for the floating live-server dev port.
func isLocalhostOrigin(origin string) bool {
	for _, prefix := range []string{"http://localhost:", "http://127.0.0.1:", "http://localhost", "http://127.0.0.1"} {
		if origin == strings.TrimSuffix(prefix, ":") || strings.HasPrefix(origin, prefix) {
			return true
		}
	}
	return false
}

// splitOrigins turns a comma-separated ALLOWED_ORIGIN into a trimmed list.
func splitOrigins(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// health is public. dev_auth tells the login page whether to offer the
// local no-password sign-in.
func health(s store.Store, devAuth bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		dbOK := s.Ping(c.Request().Context()) == nil
		return httpx.OK(c, map[string]any{
			"status":        "ok",
			"store":         s.Kind(),
			"store_healthy": dbOK,
			"dev_auth":      devAuth,
		})
	}
}

func listAudit(s store.Store) echo.HandlerFunc {
	return func(c echo.Context) error {
		p, _ := middleware.CurrentPrincipal(c)
		tenant, _ := p.TenantFilter(rbac.ModAudit, rbac.ActionView)
		entries, err := s.RecentAudit(c.Request().Context(), tenant, 200)
		if err != nil {
			return httpx.Err(c, http.StatusInternalServerError, "could not read audit log")
		}
		return httpx.OK(c, map[string]any{"entries": entries})
	}
}
