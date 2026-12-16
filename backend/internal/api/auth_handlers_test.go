package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/config"
)

func TestAPI_EndToEndAuthAndSecurity(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		AllowRegistration: true,
		EnableAPI:         true,
	})
	h := harness.Router.Handler

	// Unauthenticated /me returns 401
	rec := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Register admin user
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "admin_user",
		"password": "super-secret-password",
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	cookie1 := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, cookie1)
	assert.True(t, cookie1.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, cookie1.SameSite)
	assert.NotEmpty(t, cookie1.Value)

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

	// Login second session
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "admin_user",
		"password": "super-secret-password",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	cookie2 := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, cookie2)
	assert.NotEqual(t, cookie1.Value, cookie2.Value)

	// List sessions returns 2 active sessions
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/sessions", nil, cookie2)
	require.Equal(t, http.StatusOK, rec.Code)
	var listResp struct {
		Sessions []api.SessionResponse `json:"sessions"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	assert.Len(t, listResp.Sessions, 2)

	// Change password rotates cookie2 and revokes cookie1
	rec = doJSON(t, h, http.MethodPut, "/api/v1/auth/password", map[string]any{
		"current_password":      "super-secret-password",
		"new_password":          "rotated-secret-password",
		"revoke_other_sessions": true,
	}, cookie2)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rotatedCookie := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, rotatedCookie)
	assert.NotEqual(t, cookie2.Value, rotatedCookie.Value)

	// cookie1 must now be unauthorized
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, cookie1)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Logout clears cookie and revokes session
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/logout", nil, rotatedCookie)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	cleared := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, cleared)
	assert.Equal(t, -1, cleared.MaxAge)

	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, rotatedCookie)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}
