package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/config"
)

func TestAPI_EndToEndAuthAndSecurity(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler

	// Unauthenticated /me returns 401
	rec := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Wrong password returns 401
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"password": "wrong-password",
	})
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Login with shared password issues signed HttpOnly session cookie
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"password": testPassword,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	cookie1 := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, cookie1)
	assert.True(t, cookie1.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, cookie1.SameSite)
	assert.NotEmpty(t, cookie1.Value)

	var loginBody struct {
		Session struct {
			ExpiresAt string `json:"expires_at"`
		} `json:"session"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &loginBody))
	assert.NotEmpty(t, loginBody.Session.ExpiresAt)

	// Cross-site POST blocked by CrossOriginProtection
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	csrfReq.Header.Set("Sec-Fetch-Site", "cross-site")
	csrfReq.AddCookie(cookie1)
	csrfRec := httptest.NewRecorder()
	h.ServeHTTP(csrfRec, csrfReq)
	require.Equal(t, http.StatusForbidden, csrfRec.Code)

	// Authenticated /me succeeds
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, cookie1)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var meBody struct {
		Session struct {
			ExpiresAt string `json:"expires_at"`
		} `json:"session"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &meBody))
	assert.Equal(t, loginBody.Session.ExpiresAt, meBody.Session.ExpiresAt)

	// Tampered cookie is rejected
	tampered := *cookie1
	tampered.Value += "x"
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, &tampered)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Logout clears the cookie
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/logout", nil, cookie1)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	cleared := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, cleared)
	assert.Equal(t, -1, cleared.MaxAge)
	assert.Empty(t, cleared.Value)
}
