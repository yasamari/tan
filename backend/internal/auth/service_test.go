package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func newTestService(t *testing.T, allowReg bool) (*Service, *testutil.MemoryAuthRepo) {
	t.Helper()
	hasher, err := NewPasswordHasher()
	require.NoError(t, err)
	repo := testutil.NewMemoryAuthRepo()
	return NewService(repo, hasher, 24*time.Hour, allowReg), repo
}

func TestService_BootstrapAndRegistration(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t, false)

	cfg, err := svc.GetConfig(ctx)
	require.NoError(t, err)
	assert.False(t, cfg.HasUsers)
	assert.True(t, cfg.RegistrationEnabled)

	first, err := svc.Register(ctx, RegisterParams{
		Username:  "alice",
		Password:  "password123",
		UserAgent: "TestBrowser/1.0",
		IPAddress: "127.0.0.1",
	})
	require.NoError(t, err)
	assert.Equal(t, db.RoleAdmin, first.User.Role)

	cfg, err = svc.GetConfig(ctx)
	require.NoError(t, err)
	assert.True(t, cfg.HasUsers)
	assert.False(t, cfg.RegistrationEnabled)

	_, err = svc.Register(ctx, RegisterParams{
		Username: "bob",
		Password: "password123",
	})
	require.ErrorIs(t, err, ErrRegistrationDisabled)
}

func TestService_AuthFlowsAndSessionIsolation(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t, true)

	aliceReg, err := svc.Register(ctx, RegisterParams{
		Username:  "alice",
		Password:  "password123",
		UserAgent: "BrowserA",
		IPAddress: "10.0.0.1",
	})
	require.NoError(t, err)

	_, err = svc.Register(ctx, RegisterParams{
		Username: "ALICE",
		Password: "password123",
	})
	require.ErrorIs(t, err, ErrUsernameTaken)

	bobReg, err := svc.Register(ctx, RegisterParams{
		Username: "bob",
		Password: "password123",
	})
	require.NoError(t, err)
	assert.Equal(t, db.RoleUser, bobReg.User.Role)

	// Second login for Alice
	aliceLogin, err := svc.Login(ctx, LoginParams{
		Username:  "alice",
		Password:  "password123",
		UserAgent: "BrowserB",
		IPAddress: "10.0.0.2",
	})
	require.NoError(t, err)

	// Wrong password
	_, err = svc.Login(ctx, LoginParams{
		Username: "alice",
		Password: "wrong-password",
	})
	require.ErrorIs(t, err, ErrInvalidCredentials)

	// Non-existent user
	_, err = svc.Login(ctx, LoginParams{
		Username: "nobody",
		Password: "password123",
	})
	require.ErrorIs(t, err, ErrInvalidCredentials)

	// Bob cannot revoke Alice's session
	err = svc.RevokeSession(ctx, bobReg.User.ID, aliceLogin.Session.ID)
	require.ErrorIs(t, err, ErrSessionNotFound)

	// Change Alice's password using aliceLogin session, revoking aliceReg session and rotating aliceLogin token
	cpRes, err := svc.ChangePassword(ctx, ChangePasswordParams{
		UserID:              aliceReg.User.ID,
		CurrentSessionID:    aliceLogin.Session.ID,
		CurrentPassword:     "password123",
		NewPassword:         "new-strong-password",
		RevokeOtherSessions: true,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), cpRes.RevokedCount)
	assert.NotEqual(t, aliceLogin.RawToken, cpRes.RawToken)

	// Old token for aliceLogin and revoked aliceReg must fail authentication
	_, err = svc.Authenticate(ctx, aliceLogin.RawToken)
	require.ErrorIs(t, err, ErrUnauthorized)

	_, err = svc.Authenticate(ctx, aliceReg.RawToken)
	require.ErrorIs(t, err, ErrUnauthorized)

	// Rotated token works
	_, err = svc.Authenticate(ctx, cpRes.RawToken)
	require.NoError(t, err)

	// Login with new password works; old password fails
	_, err = svc.Login(ctx, LoginParams{Username: "alice", Password: "password123"})
	require.ErrorIs(t, err, ErrInvalidCredentials)

	_, err = svc.Login(ctx, LoginParams{Username: "alice", Password: "new-strong-password"})
	require.NoError(t, err)

	// Logout invalidates session
	require.NoError(t, svc.Logout(ctx, aliceReg.User.ID, cpRes.Session.ID))

	_, err = svc.Authenticate(ctx, cpRes.RawToken)
	require.ErrorIs(t, err, ErrUnauthorized)
}
