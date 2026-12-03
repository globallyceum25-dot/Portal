// Package auth issues and validates the portal's session tokens and holds the
// authentication handlers. A session token is an HS256 JWT that only proves
// who the caller is (subject = account ID). What the account may do is looked
// up from its current roles on every request, so approvals, role changes and
// suspensions take effect immediately.
package auth

import (
	"time"

	"github.com/golang-jwt/jwt/v5"

	"lyceumconnect/backend/internal/config"
	"lyceumconnect/backend/internal/models"
)

// Claims is the JWT payload: identity only, never permissions.
type Claims struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	jwt.RegisteredClaims
}

// Issue mints a signed token for an authenticated user.
func Issue(cfg config.Config, u models.User) (string, time.Time, error) {
	exp := time.Now().Add(time.Duration(cfg.JWTTTLMinutes) * time.Minute)
	claims := Claims{
		Email: u.Email,
		Name:  u.Name,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(exp),
			Issuer:    "lyceum-connect",
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(cfg.JWTSecret))
	return signed, exp, err
}

// Parse validates a token string and returns its claims.
func Parse(secret, tokenStr string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrTokenSignatureInvalid
		}
		return []byte(secret), nil
	}, jwt.WithIssuer("lyceum-connect"), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if claims.Subject == "" {
		return nil, jwt.ErrTokenInvalidSubject
	}
	return claims, nil
}
