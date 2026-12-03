package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// fakeSupabase serves a JWKS with one ES256 key, like a Supabase project.
func fakeSupabase(t *testing.T) (*httptest.Server, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b64 := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
	pad := func(b []byte) []byte { out := make([]byte, 32); copy(out[32-len(b):], b); return out }
	jwks := map[string]any{"keys": []map[string]any{{
		"kty": "EC", "crv": "P-256", "alg": "ES256", "use": "sig", "kid": "k1",
		"x": b64(pad(key.PublicKey.X.Bytes())), "y": b64(pad(key.PublicKey.Y.Bytes())),
	}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/.well-known/jwks.json" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	t.Cleanup(srv.Close)
	return srv, key
}

func mint(t *testing.T, key *ecdsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSupabaseVerifier(t *testing.T) {
	srv, key := fakeSupabase(t)
	v := NewSupabaseVerifier(context.Background(), srv.URL)
	base := func() jwt.MapClaims {
		return jwt.MapClaims{
			"iss": srv.URL + "/auth/v1", "aud": "authenticated", "sub": "sb-user-1",
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
			"email": "pat@acme.com", "role": "authenticated", "is_anonymous": false,
			"user_metadata": map[string]any{"full_name": "Pat Doe"},
		}
	}
	ctx := context.Background()

	u, err := v.Verify(ctx, mint(t, key, base()))
	if err != nil || u.ID != "sb-user-1" || u.Email != "pat@acme.com" || u.Name != "Pat Doe" {
		t.Fatalf("valid token rejected or misread: %+v %v", u, err)
	}

	bad := map[string]func(jwt.MapClaims){
		"anonymous":    func(c jwt.MapClaims) { c["is_anonymous"] = true },
		"wrong aud":    func(c jwt.MapClaims) { c["aud"] = "anon" },
		"wrong issuer": func(c jwt.MapClaims) { c["iss"] = "https://evil.example/auth/v1" },
		"expired":      func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() },
		"no email":     func(c jwt.MapClaims) { delete(c, "email") },
	}
	for name, mutate := range bad {
		c := base()
		mutate(c)
		if _, err := v.Verify(ctx, mint(t, key, c)); err == nil {
			t.Errorf("%s: token accepted", name)
		}
	}

	// A token signed with a different key (or an HMAC secret) is rejected.
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if _, err := v.Verify(ctx, mint(t, other, base())); err == nil {
		t.Error("token signed by an unknown key accepted")
	}
	hs, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, base()).SignedString([]byte("guess"))
	if _, err := v.Verify(ctx, hs); err == nil {
		t.Error("HS256 token accepted")
	}
}
