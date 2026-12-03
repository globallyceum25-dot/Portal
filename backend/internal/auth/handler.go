package auth

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/access"
	"lyceumconnect/backend/internal/config"
	"lyceumconnect/backend/internal/httpx"
	"lyceumconnect/backend/internal/store"
)

type Handler struct {
	cfg      config.Config
	store    store.Store
	access   *access.Service
	authr    *Authenticator    // nil until Entra ID is configured
	supabase *SupabaseVerifier // nil until SUPABASE_URL is set
}

func NewHandler(cfg config.Config, s store.Store, acc *access.Service) *Handler {
	h := &Handler{cfg: cfg, store: s, access: acc}
	if cfg.SupabaseURL != "" {
		h.supabase = NewSupabaseVerifier(context.Background(), cfg.SupabaseURL)
		log.Printf("Supabase sign-in enabled (%s)", cfg.SupabaseURL)
	}
	if cfg.Entra.Configured() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if a, err := NewAuthenticator(ctx, cfg); err != nil {
			log.Printf("Entra ID discovery failed (%v) — SSO disabled, dev-login only", err)
		} else {
			h.authr = a
			log.Printf("Entra ID SSO ready (tenant %s)", cfg.Entra.TenantID)
		}
	}
	return h
}

type devLoginReq struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// session is what every sign-in returns: a session token plus the account.
// A new account is "pending" until an administrator approves it.
func (h *Handler) session(c echo.Context, id access.Identity) error {
	user, err := h.access.SignIn(c.Request().Context(), id)
	if err != nil {
		var ae *access.Error
		if errors.As(err, &ae) {
			return httpx.Err(c, ae.Code, ae.Msg)
		}
		return httpx.Err(c, http.StatusInternalServerError, "could not sign in")
	}
	token, exp, err := Issue(h.cfg, *user)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not issue token")
	}
	return httpx.OK(c, map[string]any{"token": token, "expires_at": exp, "user": user})
}

// DevLogin signs in by email alone, for local development only. It is
// registered only when DEV_AUTH=true. It proves nothing about identity, so it
// grants nothing either: new accounts are pending like any other sign-in, and
// roles are never taken from the request.
func (h *Handler) DevLogin(c echo.Context) error {
	var req devLoginReq
	if err := c.Bind(&req); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	return h.session(c, access.Identity{Email: req.Email, Name: req.Name, Provider: "dev"})
}

type supabaseLoginReq struct {
	AccessToken string `json:"access_token"`
}

// SupabaseLogin exchanges a Supabase access token (from supabase-js after the
// user signs in) for a portal session. The token is verified against the
// Supabase project's public keys.
func (h *Handler) SupabaseLogin(c echo.Context) error {
	if h.supabase == nil {
		return httpx.Err(c, http.StatusNotImplemented, "Supabase sign-in is not configured (set SUPABASE_URL)")
	}
	var req supabaseLoginReq
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.AccessToken) == "" {
		return httpx.Err(c, http.StatusBadRequest, "access_token is required")
	}
	su, err := h.supabase.Verify(c.Request().Context(), req.AccessToken)
	if err != nil {
		return httpx.Err(c, http.StatusUnauthorized, "could not verify the Supabase session")
	}
	return h.session(c, access.Identity{Email: su.Email, Name: su.Name, Provider: "supabase", Subject: su.ID})
}

// Login begins the Microsoft Entra ID OIDC authorization-code flow: it stores a
// one-time state, nonce and PKCE verifier in short-lived cookies and redirects
// the browser to Entra's authorize endpoint.
func (h *Handler) Login(c echo.Context) error {
	if h.authr == nil {
		return httpx.Err(c, http.StatusNotImplemented,
			"Entra ID SSO not configured — set ENTRA_TENANT_ID / ENTRA_CLIENT_ID / ENTRA_CLIENT_SECRET, or use /api/auth/dev-login in development")
	}
	state, nonce, verifier := randToken(), randToken(), randToken()
	w := c.Response().Writer
	h.authr.setCookie(w, "lc_state", state)
	h.authr.setCookie(w, "lc_nonce", nonce)
	h.authr.setCookie(w, "lc_verifier", verifier)
	return c.Redirect(http.StatusFound, h.authr.authCodeURL(state, nonce, pkceChallenge(verifier)))
}

// Callback handles Entra's redirect: it validates state, exchanges the code
// (with the PKCE verifier), verifies the id_token, upserts the user, issues our
// session JWT, and redirects back to the frontend with the token in the URL
// fragment (never persisted server-side).
func (h *Handler) Callback(c echo.Context) error {
	if h.authr == nil {
		return httpx.Err(c, http.StatusNotImplemented, "Entra ID SSO not configured")
	}
	req := c.Request()
	w := c.Response().Writer

	// Validate one-time state against the cookie.
	stateCookie, err := req.Cookie("lc_state")
	if err != nil || c.QueryParam("state") == "" || c.QueryParam("state") != stateCookie.Value {
		return httpx.Err(c, http.StatusBadRequest, "invalid or expired login state")
	}
	nonceCookie, _ := req.Cookie("lc_nonce")
	verifierCookie, _ := req.Cookie("lc_verifier")
	if nonceCookie == nil || verifierCookie == nil {
		return httpx.Err(c, http.StatusBadRequest, "missing login session")
	}
	// One-time: clear immediately.
	for _, n := range []string{"lc_state", "lc_nonce", "lc_verifier"} {
		h.authr.clearCookie(w, n)
	}

	if e := c.QueryParam("error"); e != "" {
		return httpx.Err(c, http.StatusUnauthorized, "sign-in was cancelled or failed")
	}

	ec, err := h.authr.exchange(req.Context(), c.QueryParam("code"), verifierCookie.Value, nonceCookie.Value)
	if err != nil {
		return httpx.Err(c, http.StatusUnauthorized, "could not verify identity")
	}

	email, name := ec.identity()
	user, err := h.access.SignIn(req.Context(), access.Identity{Email: email, Name: name, Provider: "entra", Subject: ec.OID})
	if err != nil {
		var ae *access.Error
		if errors.As(err, &ae) {
			return httpx.Err(c, ae.Code, ae.Msg)
		}
		return httpx.Err(c, http.StatusInternalServerError, "could not provision user")
	}
	token, _, err := Issue(h.cfg, *user)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not issue token")
	}

	// Hand the token to the SPA via the fragment (kept out of server logs/referrers).
	sep := "#"
	if strings.Contains(h.cfg.FrontendURL, "#") {
		sep = "&"
	}
	return c.Redirect(http.StatusFound, h.cfg.FrontendURL+sep+"token="+token)
}
