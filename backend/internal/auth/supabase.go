package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
)

// SupabaseVerifier checks Supabase access tokens against the project's public
// signing keys (JWKS), so the backend needs no Supabase secret. It accepts
// only tokens for signed-in users ("authenticated" audience), never anonymous
// sessions.
type SupabaseVerifier struct {
	verifier *oidc.IDTokenVerifier
}

// NewSupabaseVerifier builds a verifier for https://<ref>.supabase.co.
// Keys are fetched on first use and refreshed when Supabase rotates them.
func NewSupabaseVerifier(ctx context.Context, projectURL string) *SupabaseVerifier {
	base := strings.TrimRight(projectURL, "/") + "/auth/v1"
	keys := oidc.NewRemoteKeySet(context.WithoutCancel(ctx), base+"/.well-known/jwks.json")
	return &SupabaseVerifier{verifier: oidc.NewVerifier(base, keys, &oidc.Config{
		ClientID:             "authenticated",
		SupportedSigningAlgs: []string{oidc.ES256, oidc.RS256},
	})}
}

type supabaseClaims struct {
	Email       string `json:"email"`
	IsAnonymous bool   `json:"is_anonymous"`
	Meta        struct {
		FullName string `json:"full_name"`
		Name     string `json:"name"`
	} `json:"user_metadata"`
}

// SupabaseUser is the verified identity from an access token.
type SupabaseUser struct {
	ID    string // Supabase user ID (token subject)
	Email string
	Name  string
}

// Verify checks an access token and returns who it belongs to.
func (v *SupabaseVerifier) Verify(ctx context.Context, accessToken string) (SupabaseUser, error) {
	tok, err := v.verifier.Verify(ctx, accessToken)
	if err != nil {
		return SupabaseUser{}, err
	}
	var c supabaseClaims
	if err := tok.Claims(&c); err != nil {
		return SupabaseUser{}, err
	}
	if c.IsAnonymous || strings.TrimSpace(c.Email) == "" || tok.Subject == "" {
		return SupabaseUser{}, errors.New("anonymous sessions can't sign in to the portal")
	}
	name := c.Meta.FullName
	if name == "" {
		name = c.Meta.Name
	}
	return SupabaseUser{ID: tok.Subject, Email: c.Email, Name: name}, nil
}
