package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/baelthebard42/Hulaak/control/internal/utils"
	"github.com/golang-jwt/jwt/v5"
)

func TestRequireAuth(t *testing.T) {
	t.Setenv("JWT_SECRET", "right-key")

	sign := func(token string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	valid := sign(utils.GenerateJWTKey("user-1", "right-key"))
	expired := sign(jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: "user-1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
	}).SignedString([]byte("right-key")))
	unsigned := sign(jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{
		Subject: "user-1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType))

	for name, tc := range map[string]struct {
		token string
		allow bool
	}{
		"valid":     {valid, true},
		"no cookie": {"", false},
		"garbage":   {"not-a-token", false},
		"wrong key": {sign(utils.GenerateJWTKey("user-1", "wrong-key")), false},
		"expired":   {expired, false},
		"unsigned":  {unsigned, false},
	} {
		t.Run(name, func(t *testing.T) {
			var user any
			h := RequireAuth(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				user = r.Context().Value("userID")
			}))
			req := httptest.NewRequest(http.MethodPost, "/events", nil)
			if tc.token != "" {
				req.AddCookie(&http.Cookie{Name: "access_token", Value: tc.token})
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if tc.allow && user != "user-1" {
				t.Errorf("userID = %v, status = %d", user, rec.Code)
			}
			if !tc.allow && (user != nil || rec.Code < 400) {
				t.Errorf("request got through: userID = %v, status = %d", user, rec.Code)
			}
		})
	}
}

func TestEmptySecretIsRejected(t *testing.T) {
	t.Setenv("JWT_SECRET", "")

	if _, err := utils.GenerateJWTKey("user-1", ""); err == nil {
		t.Error("signed a token with an empty key")
	}

	forged, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: "user-1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString([]byte(""))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/events", nil)
	req.AddCookie(&http.Cookie{Name: "access_token", Value: forged})
	RequireAuth(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("forged token was accepted")
	})).ServeHTTP(httptest.NewRecorder(), req)
}
