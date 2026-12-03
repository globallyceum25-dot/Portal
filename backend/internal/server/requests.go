package server

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/httpx"
	"lyceumconnect/backend/internal/lifecycle"
	"lyceumconnect/backend/internal/middleware"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// requestsAPI holds the handlers for the Service Request lifecycle.
type requestsAPI struct {
	store store.Store
	lc    *lifecycle.Service
}

// fail maps a lifecycle.Error's embedded status to the HTTP response.
func fail(c echo.Context, err error) error {
	var le *lifecycle.Error
	if errors.As(err, &le) {
		if len(le.Fields) > 0 {
			return c.JSON(le.Code, map[string]any{"error": le.Msg, "fields": le.Fields})
		}
		return httpx.Err(c, le.Code, le.Msg)
	}
	return httpx.Err(c, http.StatusInternalServerError, "unexpected error")
}

func (a *requestsAPI) listServices(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	tenant, _ := p.TenantFilter(rbac.ModCatalog, rbac.ActionView)
	svcs, err := a.store.ListServices(c.Request().Context(), tenant)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not load catalog")
	}
	return httpx.OK(c, map[string]any{"services": svcs})
}

type submitReq struct {
	ServiceID string            `json:"service_id"`
	Priority  string            `json:"priority"`
	Answers   map[string]any    `json:"answers"`
	Fields    map[string]string `json:"fields"` // older flat form
}

func (a *requestsAPI) submit(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r submitReq
	if err := c.Bind(&r); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	jc, err := a.lc.Submit(c.Request().Context(), p, lifecycle.SubmitInput{
		ServiceID: r.ServiceID, Priority: r.Priority, Answers: r.Answers, Fields: r.Fields,
	})
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusCreated, jc)
}

func (a *requestsAPI) myRequests(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	if c.QueryParam("view") == "team" {
		return a.teamRequests(c, p)
	}
	jcs, err := a.store.ListJobCardsByRequester(c.Request().Context(), p.User.ID)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not load requests")
	}
	return httpx.OK(c, map[string]any{"requests": jcs})
}

func (a *requestsAPI) getRequest(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	jc, err := a.store.GetJobCard(c.Request().Context(), c.Param("ref"))
	if err != nil || jc == nil {
		return httpx.Err(c, http.StatusNotFound, "no such request")
	}
	if !lifecycle.CanView(p, jc) {
		return httpx.Err(c, http.StatusNotFound, "no such request") // don't reveal it exists
	}
	// Tell the page whether this person can decide the waiting approval step.
	_, canApprove := lifecycle.CanApproveCurrent(p, jc)
	return httpx.OK(c, struct {
		*models.JobCard
		CanApprove bool `json:"can_approve"`
	}{jc, canApprove})
}

func (a *requestsAPI) queue(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	queue := models.Queue(c.Param("queue"))
	work := rbac.ActionFulfil
	if queue == models.QueueLGHIT {
		work = rbac.ActionReview
	}
	if !p.Can(rbac.ModRequests, work) && p.Scope(rbac.ModRequests, rbac.ActionView) <= rbac.ScopeOwn {
		return httpx.Err(c, http.StatusForbidden, "queues are for people who handle or oversee requests")
	}
	tenant, _ := p.TenantFilter(rbac.ModRequests, rbac.ActionView)
	if wt, _ := p.TenantFilter(rbac.ModRequests, work); wt == "" {
		tenant = "" // working the queue group-wide
	}
	all, err := a.store.ListJobCardsByQueue(c.Request().Context(), tenant, queue)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not load queue")
	}
	jcs := make([]models.JobCard, 0, len(all))
	for i := range all {
		if lifecycle.CanView(p, &all[i]) || lifecycle.CanWork(p, work, &all[i]) {
			jcs = append(jcs, all[i])
		}
	}
	return httpx.OK(c, map[string]any{"queue": queue, "requests": jcs})
}

// --- transition handlers ---

type noteReq struct {
	Note string `json:"note"`
}
type approveReq struct {
	Decision string `json:"decision"`
	Comment  string `json:"comment"`
}
type csatReq struct {
	Rating  int    `json:"rating"`
	Comment string `json:"comment"`
}

func (a *requestsAPI) approve(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r approveReq
	_ = c.Bind(&r)
	jc, err := a.lc.Approve(c.Request().Context(), p, c.Param("ref"), r.Decision, r.Comment)
	if err != nil {
		return fail(c, err)
	}
	return httpx.OK(c, jc)
}

func (a *requestsAPI) acknowledge(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	jc, err := a.lc.Acknowledge(c.Request().Context(), p, c.Param("ref"))
	if err != nil {
		return fail(c, err)
	}
	return httpx.OK(c, jc)
}

func (a *requestsAPI) start(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	jc, err := a.lc.Start(c.Request().Context(), p, c.Param("ref"))
	if err != nil {
		return fail(c, err)
	}
	return httpx.OK(c, jc)
}

func (a *requestsAPI) forward(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r noteReq
	_ = c.Bind(&r)
	jc, err := a.lc.Forward(c.Request().Context(), p, c.Param("ref"), r.Note)
	if err != nil {
		return fail(c, err)
	}
	return httpx.OK(c, jc)
}

func (a *requestsAPI) reject(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r noteReq
	_ = c.Bind(&r)
	jc, err := a.lc.RejectReview(c.Request().Context(), p, c.Param("ref"), r.Note)
	if err != nil {
		return fail(c, err)
	}
	return httpx.OK(c, jc)
}

func (a *requestsAPI) complete(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r noteReq
	_ = c.Bind(&r)
	jc, err := a.lc.Complete(c.Request().Context(), p, c.Param("ref"), r.Note)
	if err != nil {
		return fail(c, err)
	}
	return httpx.OK(c, jc)
}

func (a *requestsAPI) csat(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r csatReq
	if err := c.Bind(&r); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	jc, err := a.lc.SubmitCSAT(c.Request().Context(), p, c.Param("ref"), r.Rating, r.Comment)
	if err != nil {
		return fail(c, err)
	}
	return httpx.OK(c, jc)
}

// teamRequests lists every request the caller may see beyond their own — e.g.
// an HOD's department, so they can approve — filtered by requests.view scope.
func (a *requestsAPI) teamRequests(c echo.Context, p rbac.Principal) error {
	if p.Scope(rbac.ModRequests, rbac.ActionView) <= rbac.ScopeOwn {
		return httpx.OK(c, map[string]any{"requests": []models.JobCard{}})
	}
	tenant, _ := p.TenantFilter(rbac.ModRequests, rbac.ActionView)
	out := []models.JobCard{}
	for _, q := range []models.Queue{models.QueueLGHIT, models.QueueZTE, models.QueueDepartment} {
		cards, err := a.store.ListJobCardsByQueue(c.Request().Context(), tenant, q)
		if err != nil {
			return httpx.Err(c, http.StatusInternalServerError, "could not load requests")
		}
		for i := range cards {
			if lifecycle.CanView(p, &cards[i]) {
				out = append(out, cards[i])
			}
		}
	}
	return httpx.OK(c, map[string]any{"requests": out})
}
