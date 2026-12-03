package middleware

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
)

var statusMessages = map[models.AccountStatus]string{
	models.AccountPending:   "your account is waiting for an administrator to approve it",
	models.AccountSuspended: "your account has been suspended",
	models.AccountRejected:  "your request for access was declined",
}

// RequireActive lets only approved, non-suspended accounts through. Others
// get 403 with a code the frontend can show a clear message for.
func RequireActive() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			p, ok := CurrentPrincipal(c)
			if !ok {
				return c.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication required"})
			}
			if !p.Active() {
				msg := statusMessages[p.User.Status]
				if msg == "" {
					msg = "your account is not active"
				}
				return c.JSON(http.StatusForbidden, map[string]any{
					"error": msg, "code": "account_" + string(p.User.Status), "status": p.User.Status,
				})
			}
			return next(c)
		}
	}
}

// Require guards a route with a permission: the account must hold the action
// on the module at some scope. Handlers still check the scope against the
// specific record (rbac.Principal.CanOn) and filter lists by it.
func Require(m rbac.Module, a rbac.Action) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			p, ok := CurrentPrincipal(c)
			if !ok {
				return c.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication required"})
			}
			if !p.Can(m, a) {
				return c.JSON(http.StatusForbidden, map[string]any{
					"error": "you don't have permission to do this", "code": "forbidden",
					"permission": rbac.Key(m, a),
				})
			}
			return next(c)
		}
	}
}
