// Package middleware holds the API Gateway's cross-cutting request layers
// (spec §13.3): authentication and access control. All protected routes pass
// through here so identity and authorization are enforced in one place.
package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/auth"
	"lyceumconnect/backend/internal/httpx"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
)

const ctxPrincipalKey = "lc_principal"

// PrincipalLoader resolves an account ID to the account and its current
// permissions.
type PrincipalLoader func(ctx context.Context, userID string) (rbac.Principal, error)

// Auth validates the Bearer token, then loads the account and its permissions
// fresh from the store, so approvals, role changes and suspensions apply on
// the very next request. Requests without a valid token get 401.
func Auth(secret string, load PrincipalLoader) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Request().Header.Get("Authorization")
			if !strings.HasPrefix(h, "Bearer ") {
				return httpx.Err(c, http.StatusUnauthorized, "missing bearer token")
			}
			claims, err := auth.Parse(secret, strings.TrimPrefix(h, "Bearer "))
			if err != nil {
				return httpx.Err(c, http.StatusUnauthorized, "invalid or expired token")
			}
			p, err := load(c.Request().Context(), claims.Subject)
			if err != nil {
				return httpx.Err(c, http.StatusUnauthorized, "account not found")
			}
			c.Set(ctxPrincipalKey, p)
			return next(c)
		}
	}
}

// CurrentPrincipal returns the account and permissions set by Auth.
func CurrentPrincipal(c echo.Context) (rbac.Principal, bool) {
	p, ok := c.Get(ctxPrincipalKey).(rbac.Principal)
	return p, ok
}

// CurrentUser returns the authenticated account set by Auth.
func CurrentUser(c echo.Context) (models.User, bool) {
	p, ok := CurrentPrincipal(c)
	return p.User, ok
}
