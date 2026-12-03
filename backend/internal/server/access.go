package server

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/access"
	"lyceumconnect/backend/internal/httpx"
	"lyceumconnect/backend/internal/middleware"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// accessAPI serves accounts, roles and the signed-in user's own access.
type accessAPI struct {
	acc   *access.Service
	store store.Store
}

func accessFail(c echo.Context, err error) error {
	var ae *access.Error
	if errors.As(err, &ae) {
		return httpx.Err(c, ae.Code, ae.Msg)
	}
	return httpx.Err(c, http.StatusInternalServerError, "unexpected error")
}

type roleRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// me returns the account, its status and — when active — its roles and
// effective permissions ("module.action" → scope) so the frontend can show
// only what the person may use. The backend still checks every request.
func (a *accessAPI) me(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	out := map[string]any{"user": p.User, "status": p.User.Status}
	roles := []roleRef{}
	for _, id := range p.User.RoleIDs {
		if r, err := a.store.GetRole(c.Request().Context(), id); err == nil && r != nil {
			roles = append(roles, roleRef{ID: r.ID, Name: r.Name})
		}
	}
	perms := map[string]string{}
	if p.Active() {
		for k, s := range p.Perms {
			perms[k] = s.String()
		}
	} else {
		roles = []roleRef{} // carried-over roles grant nothing until approval
	}
	out["roles"] = roles
	out["permissions"] = perms
	return httpx.OK(c, out)
}

func (a *accessAPI) requestAccess(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var in access.AccessRequest
	if err := c.Bind(&in); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	u, err := a.acc.RequestAccess(c.Request().Context(), p, in)
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, u)
}

func (a *accessAPI) listCompanies(c echo.Context) error {
	ts, err := a.store.ListTenants(c.Request().Context())
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not load companies")
	}
	return httpx.OK(c, map[string]any{"companies": ts})
}

// ---- accounts ----------------------------------------------------------------

func (a *accessAPI) listUsers(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	us, err := a.acc.ListUsers(c.Request().Context(), p, models.AccountStatus(c.QueryParam("status")))
	if err != nil {
		return accessFail(c, err)
	}
	if us == nil {
		us = []models.User{}
	}
	return httpx.OK(c, map[string]any{"users": us})
}

func (a *accessAPI) getUser(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	u, err := a.acc.GetUser(c.Request().Context(), p, c.Param("id"))
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, u)
}

func (a *accessAPI) approve(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var d access.Decision
	if err := c.Bind(&d); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	u, err := a.acc.Approve(c.Request().Context(), p, c.Param("id"), d)
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, u)
}

type reasonReq struct {
	Reason string `json:"reason"`
}

func (a *accessAPI) reject(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r reasonReq
	_ = c.Bind(&r)
	u, err := a.acc.Reject(c.Request().Context(), p, c.Param("id"), r.Reason)
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, u)
}

func (a *accessAPI) suspend(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r reasonReq
	_ = c.Bind(&r)
	u, err := a.acc.Suspend(c.Request().Context(), p, c.Param("id"), r.Reason)
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, u)
}

func (a *accessAPI) reactivate(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	u, err := a.acc.Reactivate(c.Request().Context(), p, c.Param("id"))
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, u)
}

func (a *accessAPI) setAccess(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var d access.Decision
	if err := c.Bind(&d); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	u, err := a.acc.SetAccess(c.Request().Context(), p, c.Param("id"), d)
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, u)
}

func (a *accessAPI) invite(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var in access.Invite
	if err := c.Bind(&in); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	u, err := a.acc.Invite(c.Request().Context(), p, in)
	if err != nil {
		return accessFail(c, err)
	}
	return c.JSON(http.StatusCreated, u)
}

func (a *accessAPI) deleteUser(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	if err := a.acc.Delete(c.Request().Context(), p, c.Param("id")); err != nil {
		return accessFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *accessAPI) accessReview(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	rows, err := a.acc.AccessReview(c.Request().Context(), p)
	if err != nil {
		return accessFail(c, err)
	}
	if rows == nil {
		rows = []access.ReviewRow{}
	}
	return httpx.OK(c, map[string]any{"accounts": rows})
}

// ---- roles --------------------------------------------------------------------

// catalog lists every module, its actions and the scopes that apply, for the
// role editor's permission matrix.
func (a *accessAPI) catalog(c echo.Context) error {
	return httpx.OK(c, map[string]any{
		"modules": rbac.Catalog,
		"scopes":  []string{"own", "department", "company", "group"},
	})
}

func (a *accessAPI) listRoles(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	rs, err := a.acc.ListRoles(c.Request().Context(), p)
	if err != nil {
		return accessFail(c, err)
	}
	if rs == nil {
		rs = []access.RoleView{}
	}
	return httpx.OK(c, map[string]any{"roles": rs})
}

func (a *accessAPI) getRole(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	r, err := a.acc.GetRole(c.Request().Context(), p, c.Param("id"))
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, r)
}

func (a *accessAPI) createRole(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var in access.RoleInput
	if err := c.Bind(&in); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	r, err := a.acc.CreateRole(c.Request().Context(), p, in)
	if err != nil {
		return accessFail(c, err)
	}
	return c.JSON(http.StatusCreated, r)
}

func (a *accessAPI) updateRole(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var in access.RoleInput
	if err := c.Bind(&in); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	r, err := a.acc.UpdateRole(c.Request().Context(), p, c.Param("id"), in)
	if err != nil {
		return accessFail(c, err)
	}
	return httpx.OK(c, r)
}

func (a *accessAPI) deleteRole(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	if err := a.acc.DeleteRole(c.Request().Context(), p, c.Param("id")); err != nil {
		return accessFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// ---- companies ------------------------------------------------------------------

type companyReq struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (a *accessAPI) createCompany(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r companyReq
	if err := c.Bind(&r); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	t, err := a.acc.CreateTenant(c.Request().Context(), p, r.ID, r.Name)
	if err != nil {
		return accessFail(c, err)
	}
	return c.JSON(http.StatusCreated, t)
}
