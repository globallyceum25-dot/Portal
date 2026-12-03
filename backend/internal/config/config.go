// Package config loads runtime configuration from the environment.
// The API Gateway (spec §13.3) never lets secrets reach the client — they live
// here, server-side, sourced from env / a secrets manager in production.
package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port        string
	DatabaseURL string // empty => in-memory dev store (no Postgres required)
	// DBSchema is the Postgres schema for the backend's tables. Set it when the
	// database is shared (e.g. the Portal's Supabase project): "lyceum_api".
	DBSchema      string
	JWTSecret     string
	JWTTTLMinutes int
	DevAuth       bool // enables /api/auth/dev-login for local development
	RateLimit     int  // requests per second per client IP (default 20)
	AllowedOrigin string
	FrontendURL   string // where Entra callback redirects back with the session token
	Entra         Entra
	// SupabaseURL (e.g. https://<ref>.supabase.co) lets people sign in with
	// their Supabase session: the backend verifies the access token against the
	// project's public signing keys. Empty disables /api/auth/supabase.
	SupabaseURL string
	// SupabaseServiceKey (service_role) lets the backend keep request
	// attachments in a private Supabase Storage bucket. Server-side only.
	SupabaseServiceKey string
	AttachmentsBucket  string
	// RefTimezone decides when a new year's reference numbers start.
	RefTimezone string
	// BootstrapSuperAdmins lists emails that become Group Super Admin on sign-in
	// while no active Super Admin exists. Used once, to create the first admin.
	BootstrapSuperAdmins []string
	NIM                  NIM
	Slack                Slack
}

// Slack configures the Slack Integration Hub (spec §6). Unset => the log
// transport is used (events are logged, not sent). BotToken enables real
// per-channel posting; WebhookURL is a single-channel fallback.
type Slack struct {
	BotToken      string
	WebhookURL    string
	SigningSecret string // verifies inbound interactions/slash commands
}

func (s Slack) Outbound() string {
	if s.BotToken != "" {
		return "bot"
	}
	if s.WebhookURL != "" {
		return "webhook"
	}
	return "log"
}

// NIM configures the NVIDIA NIM endpoint used for the meeting AI pipeline
// (Nemotron, spec §13.1). Unset => the heuristic analyzer is used.
type NIM struct {
	BaseURL string
	APIKey  string
	Model   string
}

func (n NIM) Configured() bool { return n.APIKey != "" && n.BaseURL != "" }

// Entra holds Microsoft Entra ID (Azure AD) OIDC settings. When unset, SSO
// endpoints return 501 and the dev-login path is used instead.
type Entra struct {
	TenantID     string
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

func (e Entra) Configured() bool {
	return e.TenantID != "" && e.ClientID != "" && e.ClientSecret != ""
}

func Load() Config {
	return Config{
		Port:                 getenv("PORT", "8090"),
		DatabaseURL:          getenv("DATABASE_URL", ""),
		DBSchema:             getenv("DB_SCHEMA", ""),
		JWTSecret:            getenv("JWT_SECRET", "dev-insecure-change-me"),
		JWTTTLMinutes:        getenvInt("JWT_TTL_MINUTES", 60),
		DevAuth:              getenvBool("DEV_AUTH", false),
		RateLimit:            getenvInt("RATE_LIMIT_PER_SECOND", 20),
		AllowedOrigin:        getenv("ALLOWED_ORIGIN", "http://localhost:8085"),
		FrontendURL:          getenv("FRONTEND_URL", "http://localhost:8085/login.html"),
		SupabaseURL:          strings.TrimRight(getenv("SUPABASE_URL", ""), "/"),
		SupabaseServiceKey:   getenv("SUPABASE_SERVICE_ROLE_KEY", ""),
		AttachmentsBucket:    getenv("ATTACHMENTS_BUCKET", "lyceum-request-files"),
		RefTimezone:          getenv("REF_TIMEZONE", "Asia/Colombo"),
		BootstrapSuperAdmins: splitList(getenv("BOOTSTRAP_SUPER_ADMINS", "")),
		Entra: Entra{
			TenantID:     getenv("ENTRA_TENANT_ID", ""),
			ClientID:     getenv("ENTRA_CLIENT_ID", ""),
			ClientSecret: getenv("ENTRA_CLIENT_SECRET", ""),
			RedirectURL:  getenv("ENTRA_REDIRECT_URL", "http://localhost:8090/api/auth/callback"),
		},
		NIM: NIM{
			BaseURL: getenv("NVIDIA_NIM_BASE_URL", ""),
			APIKey:  getenv("NVIDIA_NIM_API_KEY", ""),
			Model:   getenv("NVIDIA_NIM_MODEL", "nvidia/llama-3.1-nemotron-70b-instruct"),
		},
		Slack: Slack{
			BotToken:      getenv("SLACK_BOT_TOKEN", ""),
			WebhookURL:    getenv("SLACK_WEBHOOK_URL", ""),
			SigningSecret: getenv("SLACK_SIGNING_SECRET", ""),
		},
	}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getenvInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getenvBool(k string, def bool) bool {
	if v := os.Getenv(k); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
