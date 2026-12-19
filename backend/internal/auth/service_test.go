package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/yasamari/tan/backend/internal/config"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("secret-password"), bcrypt.MinCost)
	require.NoError(t, err)
	svc, err := NewService(config.AuthConfig{
		PasswordHash: string(hash),
		CookieName:   "tan_session",
		SessionTTL:   time.Hour,
	})
	require.NoError(t, err)
	return svc
}

func TestNewService_Validation(t *testing.T) {
	_, err := NewService(config.AuthConfig{PasswordHash: ""})
	require.Error(t, err)

	_, err = NewService(config.AuthConfig{PasswordHash: "not-a-hash"})
	require.Error(t, err)
}

func TestService_LoginAndAuthenticate(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	svc.now = func() time.Time { return now }

	res, err := svc.Login(ctx, LoginParams{Password: "secret-password"})
	require.NoError(t, err)
	require.NotEmpty(t, res.RawToken)
	assert.Equal(t, now.Add(time.Hour), res.ExpiresAt)

	sess, err := svc.Authenticate(ctx, res.RawToken)
	require.NoError(t, err)
	assert.Equal(t, now.Add(time.Hour), sess.ExpiresAt)

	// Tokens are stateless and remain valid across service instances with the same hash.
	other := newTestServiceWithNow(t, svc.passwordHash, now)
	_, err = other.Authenticate(ctx, res.RawToken)
	require.NoError(t, err)

	// Tampered token and empty token are rejected.
	_, err = svc.Authenticate(ctx, res.RawToken+"x")
	require.ErrorIs(t, err, ErrUnauthorized)
	_, err = svc.Authenticate(ctx, "")
	require.ErrorIs(t, err, ErrUnauthorized)

	// Expired token is rejected.
	svc.now = func() time.Time { return now.Add(2 * time.Hour) }
	_, err = svc.Authenticate(ctx, res.RawToken)
	require.ErrorIs(t, err, ErrUnauthorized)
}

func newTestServiceWithNow(t *testing.T, hash string, now time.Time) *Service {
	t.Helper()
	svc, err := NewService(config.AuthConfig{
		PasswordHash: hash,
		CookieName:   "tan_session",
		SessionTTL:   time.Hour,
	})
	require.NoError(t, err)
	svc.now = func() time.Time { return now }
	return svc
}

func TestService_LoginRejectsWrongPassword(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	_, err := svc.Login(ctx, LoginParams{Password: "wrong-password"})
	require.ErrorIs(t, err, ErrInvalidCredentials)
	_, err = svc.Login(ctx, LoginParams{Password: ""})
	require.ErrorIs(t, err, ErrInvalidCredentials)
}
