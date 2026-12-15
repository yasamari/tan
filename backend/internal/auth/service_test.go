package auth

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

type fakeAuthRepo struct {
	mu       sync.Mutex
	users    map[uuid.UUID]*db.User
	sessions map[uuid.UUID]*db.Session
	pingErr  error
}

func newFakeAuthRepo() *fakeAuthRepo {
	return &fakeAuthRepo{
		users:    make(map[uuid.UUID]*db.User),
		sessions: make(map[uuid.UUID]*db.Session),
	}
}

func (f *fakeAuthRepo) Ping(_ context.Context) error {
	return f.pingErr
}

func (f *fakeAuthRepo) CountUsers(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return int64(len(f.users)), nil
}

func (f *fakeAuthRepo) CreateUserWithBootstrap(_ context.Context, username, passwordHash string, allowRegistration bool) (*db.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, u := range f.users {
		if strings.EqualFold(u.Username, username) {
			return nil, db.ErrUsernameTaken
		}
	}

	role := db.RoleUser
	if len(f.users) == 0 {
		role = db.RoleAdmin
	} else if !allowRegistration {
		return nil, db.ErrRegistrationDisabled
	}

	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	u := &db.User{
		ID:           id,
		Username:     username,
		PasswordHash: passwordHash,
		Role:         role,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	f.users[id] = u
	cp := *u
	return &cp, nil
}

func (f *fakeAuthRepo) GetUserByUsername(_ context.Context, username string) (*db.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Username, username) {
			cp := *u
			return &cp, nil
		}
	}
	return nil, db.ErrNotFound
}

func (f *fakeAuthRepo) GetUserByID(_ context.Context, id uuid.UUID) (*db.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (f *fakeAuthRepo) UpdateUserPassword(
	_ context.Context,
	userID uuid.UUID,
	newPasswordHash string,
	currentSessionID uuid.UUID,
	newTokenHash []byte,
	revokeOthers bool,
) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	u, ok := f.users[userID]
	if !ok {
		return 0, db.ErrNotFound
	}
	u.PasswordHash = newPasswordHash
	u.UpdatedAt = time.Now().UTC()

	if currentSessionID != uuid.Nil && len(newTokenHash) > 0 {
		s, ok := f.sessions[currentSessionID]
		if !ok || s.UserID != userID {
			return 0, db.ErrNotFound
		}
		s.TokenHash = append([]byte(nil), newTokenHash...)
		s.LastUsedAt = time.Now().UTC()
	}

	var revoked int64
	if revokeOthers {
		for id, s := range f.sessions {
			if s.UserID == userID && id != currentSessionID {
				delete(f.sessions, id)
				revoked++
			}
		}
	}
	return revoked, nil
}

func (f *fakeAuthRepo) CreateSession(_ context.Context, session *db.Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *session
	cp.TokenHash = append([]byte(nil), session.TokenHash...)
	f.sessions[session.ID] = &cp
	return nil
}

func (f *fakeAuthRepo) GetSessionWithUserByTokenHash(_ context.Context, tokenHash []byte) (*db.Session, *db.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	for _, s := range f.sessions {
		if bytes.Equal(s.TokenHash, tokenHash) && s.ExpiresAt.After(now) {
			u, ok := f.users[s.UserID]
			if !ok {
				return nil, nil, db.ErrNotFound
			}
			sc := *s
			uc := *u
			return &sc, &uc, nil
		}
	}
	return nil, nil, db.ErrNotFound
}

func (f *fakeAuthRepo) TouchSession(_ context.Context, sessionID uuid.UUID, lastUsedAt time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.sessions[sessionID]; ok {
		s.LastUsedAt = lastUsedAt
	}
	return nil
}

func (f *fakeAuthRepo) ListUserSessions(_ context.Context, userID uuid.UUID) ([]db.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	var out []db.Session
	for _, s := range f.sessions {
		if s.UserID == userID && s.ExpiresAt.After(now) {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (f *fakeAuthRepo) DeleteSession(_ context.Context, sessionID, userID uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[sessionID]
	if !ok || s.UserID != userID {
		return false, nil
	}
	delete(f.sessions, sessionID)
	return true, nil
}

func (f *fakeAuthRepo) DeleteOtherSessions(_ context.Context, userID, keepSessionID uuid.UUID) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var count int64
	for id, s := range f.sessions {
		if s.UserID == userID && id != keepSessionID {
			delete(f.sessions, id)
			count++
		}
	}
	return count, nil
}

func (f *fakeAuthRepo) DeleteExpiredSessions(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	var count int64
	for id, s := range f.sessions {
		if !s.ExpiresAt.After(now) {
			delete(f.sessions, id)
			count++
		}
	}
	return count, nil
}

func newTestService(t *testing.T, allowReg bool) (*Service, *fakeAuthRepo) {
	t.Helper()
	hasher, err := NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher() error = %v", err)
	}
	repo := newFakeAuthRepo()
	return NewService(repo, hasher, 24*time.Hour, allowReg), repo
}

func TestService_BootstrapAndRegistration(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t, false)

	cfg, err := svc.GetConfig(ctx)
	if err != nil {
		t.Fatalf("GetConfig() error = %v", err)
	}
	if cfg.HasUsers || !cfg.RegistrationEnabled {
		t.Fatalf("initial GetConfig() = %+v, want HasUsers=false RegistrationEnabled=true", cfg)
	}

	first, err := svc.Register(ctx, RegisterParams{
		Username:  "alice",
		Password:  "password123",
		UserAgent: "TestBrowser/1.0",
		IPAddress: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("first Register() error = %v", err)
	}
	if first.User.Role != db.RoleAdmin {
		t.Fatalf("first user role = %q, want %q", first.User.Role, db.RoleAdmin)
	}

	cfg, err = svc.GetConfig(ctx)
	if err != nil {
		t.Fatalf("GetConfig() after first user error = %v", err)
	}
	if !cfg.HasUsers || cfg.RegistrationEnabled {
		t.Fatalf("after bootstrap GetConfig() = %+v, want HasUsers=true RegistrationEnabled=false", cfg)
	}

	_, err = svc.Register(ctx, RegisterParams{
		Username: "bob",
		Password: "password123",
	})
	if !errors.Is(err, ErrRegistrationDisabled) {
		t.Fatalf("second Register() when disabled err = %v, want ErrRegistrationDisabled", err)
	}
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
	if err != nil {
		t.Fatalf("Register(alice) error = %v", err)
	}

	if _, err := svc.Register(ctx, RegisterParams{
		Username: "ALICE",
		Password: "password123",
	}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate Register(ALICE) err = %v, want ErrUsernameTaken", err)
	}

	bobReg, err := svc.Register(ctx, RegisterParams{
		Username: "bob",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("Register(bob) error = %v", err)
	}
	if bobReg.User.Role != db.RoleUser {
		t.Fatalf("second user role = %q, want %q", bobReg.User.Role, db.RoleUser)
	}

	// Second login for Alice
	aliceLogin, err := svc.Login(ctx, LoginParams{
		Username:  "alice",
		Password:  "password123",
		UserAgent: "BrowserB",
		IPAddress: "10.0.0.2",
	})
	if err != nil {
		t.Fatalf("Login(alice) error = %v", err)
	}

	// Wrong password
	if _, err := svc.Login(ctx, LoginParams{
		Username: "alice",
		Password: "wrong-password",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login(wrong password) err = %v, want ErrInvalidCredentials", err)
	}

	// Non-existent user
	if _, err := svc.Login(ctx, LoginParams{
		Username: "nobody",
		Password: "password123",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login(nobody) err = %v, want ErrInvalidCredentials", err)
	}

	// Bob cannot revoke Alice's session
	if err := svc.RevokeSession(ctx, bobReg.User.ID, aliceLogin.Session.ID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("cross-user RevokeSession err = %v, want ErrSessionNotFound", err)
	}

	// Change Alice's password using aliceLogin session, revoking aliceReg session and rotating aliceLogin token
	cpRes, err := svc.ChangePassword(ctx, ChangePasswordParams{
		UserID:              aliceReg.User.ID,
		CurrentSessionID:    aliceLogin.Session.ID,
		CurrentPassword:     "password123",
		NewPassword:         "new-strong-password",
		RevokeOtherSessions: true,
	})
	if err != nil {
		t.Fatalf("ChangePassword() error = %v", err)
	}
	if cpRes.RevokedCount != 1 {
		t.Fatalf("RevokedCount = %d, want 1", cpRes.RevokedCount)
	}
	if cpRes.RawToken == aliceLogin.RawToken {
		t.Fatalf("expected rotated session token after password change")
	}

	// Old token for aliceLogin and revoked aliceReg must fail authentication
	if _, err := svc.Authenticate(ctx, aliceLogin.RawToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("old token Authenticate err = %v, want ErrUnauthorized", err)
	}
	if _, err := svc.Authenticate(ctx, aliceReg.RawToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked session Authenticate err = %v, want ErrUnauthorized", err)
	}

	// Rotated token works
	if _, err := svc.Authenticate(ctx, cpRes.RawToken); err != nil {
		t.Fatalf("rotated token Authenticate error = %v", err)
	}

	// Login with new password works; old password fails
	if _, err := svc.Login(ctx, LoginParams{Username: "alice", Password: "password123"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("login with old password should fail")
	}
	if _, err := svc.Login(ctx, LoginParams{Username: "alice", Password: "new-strong-password"}); err != nil {
		t.Fatalf("login with new password error = %v", err)
	}

	// Logout invalidates session
	if err := svc.Logout(ctx, aliceReg.User.ID, cpRes.Session.ID); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if _, err := svc.Authenticate(ctx, cpRes.RawToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("logged-out token Authenticate err = %v, want ErrUnauthorized", err)
	}
}
