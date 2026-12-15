package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

var (
	ErrInvalidCredentials     = errors.New("invalid username or password")
	ErrInvalidCurrentPassword = errors.New("current password is incorrect")
	ErrUsernameTaken          = errors.New("username already taken")
	ErrRegistrationDisabled   = errors.New("registration is disabled")
	ErrSessionNotFound        = errors.New("session not found")
	ErrUnauthorized           = errors.New("authentication required")
)

const (
	sessionTouchInterval = 5 * time.Minute
	maxUserAgentLen      = 512
	maxIPAddressLen      = 64
)

// AuthConfig reports public authentication capabilities.
type AuthConfig struct {
	RegistrationEnabled bool
	HasUsers            bool
}

// RegisterParams carries inputs for registering a user and starting a session.
type RegisterParams struct {
	Username  string
	Password  string
	UserAgent string
	IPAddress string
}

// LoginParams carries inputs for authenticating an existing user.
type LoginParams struct {
	Username  string
	Password  string
	UserAgent string
	IPAddress string
}

// ChangePasswordParams carries inputs for updating the authenticated user's password.
type ChangePasswordParams struct {
	UserID              uuid.UUID
	CurrentSessionID    uuid.UUID
	CurrentPassword     string
	NewPassword         string
	RevokeOtherSessions bool
}

// AuthResult contains the authenticated user, session metadata, and raw cookie secret.
type AuthResult struct {
	User     *db.User
	Session  *db.Session
	RawToken string
}

// AuthenticatedSession binds an active session to its owning user.
type AuthenticatedSession struct {
	User    *db.User
	Session *db.Session
}

// ChangePasswordResult returns the rotated current session and count of revoked sessions.
type ChangePasswordResult struct {
	Session      *db.Session
	RawToken     string
	RevokedCount int64
}

// SessionInfo exposes session metadata without sensitive token digests.
type SessionInfo struct {
	ID         uuid.UUID
	UserAgent  string
	IPAddress  string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
	Current    bool
}

// Service implements user authentication and session management workflows.
type Service struct {
	repo              db.AuthRepository
	hasher            *PasswordHasher
	sessionTTL        time.Duration
	allowRegistration bool
	now               func() time.Time
}

// NewService constructs an authentication Service.
func NewService(repo db.AuthRepository, hasher *PasswordHasher, sessionTTL time.Duration, allowRegistration bool) *Service {
	return &Service{
		repo:              repo,
		hasher:            hasher,
		sessionTTL:        sessionTTL,
		allowRegistration: allowRegistration,
		now:               func() time.Time { return time.Now().UTC() },
	}
}

// GetConfig returns whether user registration is open and whether any user exists yet.
func (s *Service) GetConfig(ctx context.Context) (AuthConfig, error) {
	count, err := s.repo.CountUsers(ctx)
	if err != nil {
		return AuthConfig{}, fmt.Errorf("count users: %w", err)
	}
	hasUsers := count > 0
	return AuthConfig{
		RegistrationEnabled: s.allowRegistration || !hasUsers,
		HasUsers:            hasUsers,
	}, nil
}

// Register creates a new user account (bootstrapping the first user as admin) and issues a session.
func (s *Service) Register(ctx context.Context, params RegisterParams) (*AuthResult, error) {
	username := NormalizeUsername(params.Username)
	var fieldErrs []FieldError
	if fe := ValidateUsername(username); fe != nil {
		fieldErrs = append(fieldErrs, *fe)
	}
	if fe := ValidatePassword("password", params.Password); fe != nil {
		fieldErrs = append(fieldErrs, *fe)
	}
	if len(fieldErrs) > 0 {
		return nil, &ValidationError{Fields: fieldErrs}
	}

	hash, err := s.hasher.Hash(params.Password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user, err := s.repo.CreateUserWithBootstrap(ctx, username, hash, s.allowRegistration)
	if err != nil {
		if errors.Is(err, db.ErrUsernameTaken) {
			return nil, ErrUsernameTaken
		}
		if errors.Is(err, db.ErrRegistrationDisabled) {
			return nil, ErrRegistrationDisabled
		}
		return nil, fmt.Errorf("create user: %w", err)
	}

	sess, rawToken, err := s.newSession(ctx, user.ID, params.UserAgent, params.IPAddress)
	if err != nil {
		return nil, err
	}

	return &AuthResult{
		User:     user,
		Session:  sess,
		RawToken: rawToken,
	}, nil
}

// Login validates credentials and creates a new persisted session.
func (s *Service) Login(ctx context.Context, params LoginParams) (*AuthResult, error) {
	username := NormalizeUsername(params.Username)
	if username == "" || params.Password == "" {
		s.hasher.VerifyDummy(params.Password)
		return nil, ErrInvalidCredentials
	}

	user, err := s.repo.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			s.hasher.VerifyDummy(params.Password)
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("lookup user: %w", err)
	}

	ok, err := s.hasher.Verify(params.Password, user.PasswordHash)
	if err != nil || !ok {
		return nil, ErrInvalidCredentials
	}

	sess, rawToken, err := s.newSession(ctx, user.ID, params.UserAgent, params.IPAddress)
	if err != nil {
		return nil, err
	}

	return &AuthResult{
		User:     user,
		Session:  sess,
		RawToken: rawToken,
	}, nil
}

// Authenticate resolves a raw session cookie value to its active session and user.
func (s *Service) Authenticate(ctx context.Context, rawToken string) (*AuthenticatedSession, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, ErrUnauthorized
	}

	tokenHash := HashSessionToken(rawToken)
	sess, user, err := s.repo.GetSessionWithUserByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("authenticate session: %w", err)
	}

	now := s.now()
	if !sess.ExpiresAt.After(now) {
		return nil, ErrUnauthorized
	}

	if now.Sub(sess.LastUsedAt) >= sessionTouchInterval {
		if err := s.repo.TouchSession(ctx, sess.ID, now); err == nil {
			sess.LastUsedAt = now
		}
	}

	return &AuthenticatedSession{
		User:    user,
		Session: sess,
	}, nil
}

// Logout revokes the caller's current session.
func (s *Service) Logout(ctx context.Context, userID, sessionID uuid.UUID) error {
	_, err := s.repo.DeleteSession(ctx, sessionID, userID)
	return err
}

// ChangePassword verifies the current password, updates the password hash, rotates the current session token,
// and optionally revokes all other sessions for the user.
func (s *Service) ChangePassword(ctx context.Context, params ChangePasswordParams) (*ChangePasswordResult, error) {
	var fieldErrs []FieldError
	if params.CurrentPassword == "" {
		fieldErrs = append(fieldErrs, FieldError{
			Field:   "current_password",
			Message: "Current password is required",
		})
	}
	if fe := ValidatePassword("new_password", params.NewPassword); fe != nil {
		fieldErrs = append(fieldErrs, *fe)
	}
	if len(fieldErrs) > 0 {
		return nil, &ValidationError{Fields: fieldErrs}
	}

	if params.CurrentPassword == params.NewPassword {
		return nil, &ValidationError{
			Fields: []FieldError{{
				Field:   "new_password",
				Message: "New password must be different from current password",
			}},
		}
	}

	user, err := s.repo.GetUserByID(ctx, params.UserID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("load user: %w", err)
	}

	ok, err := s.hasher.Verify(params.CurrentPassword, user.PasswordHash)
	if err != nil || !ok {
		return nil, ErrInvalidCurrentPassword
	}

	newHash, err := s.hasher.Hash(params.NewPassword)
	if err != nil {
		return nil, fmt.Errorf("hash new password: %w", err)
	}

	newRawToken, newTokenHash, err := GenerateSessionToken()
	if err != nil {
		return nil, err
	}

	revokedCount, err := s.repo.UpdateUserPassword(
		ctx,
		user.ID,
		newHash,
		params.CurrentSessionID,
		newTokenHash,
		params.RevokeOtherSessions,
	)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("update password: %w", err)
	}

	sessions, err := s.repo.ListUserSessions(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("reload session: %w", err)
	}
	var current *db.Session
	for i := range sessions {
		if sessions[i].ID == params.CurrentSessionID {
			current = &sessions[i]
			break
		}
	}
	if current == nil {
		now := s.now()
		current = &db.Session{
			ID:         params.CurrentSessionID,
			UserID:     user.ID,
			LastUsedAt: now,
			ExpiresAt:  now.Add(s.sessionTTL),
		}
	}

	return &ChangePasswordResult{
		Session:      current,
		RawToken:     newRawToken,
		RevokedCount: revokedCount,
	}, nil
}

// ListSessions lists active non-expired sessions for the given user.
func (s *Service) ListSessions(ctx context.Context, userID, currentSessionID uuid.UUID) ([]SessionInfo, error) {
	rows, err := s.repo.ListUserSessions(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}

	out := make([]SessionInfo, 0, len(rows))
	for _, row := range rows {
		out = append(out, SessionInfo{
			ID:         row.ID,
			UserAgent:  row.UserAgent,
			IPAddress:  row.IPAddress,
			CreatedAt:  row.CreatedAt,
			LastUsedAt: row.LastUsedAt,
			ExpiresAt:  row.ExpiresAt,
			Current:    row.ID == currentSessionID,
		})
	}
	return out, nil
}

// RevokeSession deletes a specific session owned by userID.
func (s *Service) RevokeSession(ctx context.Context, userID, targetSessionID uuid.UUID) error {
	deleted, err := s.repo.DeleteSession(ctx, targetSessionID, userID)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	if !deleted {
		return ErrSessionNotFound
	}
	return nil
}

// RevokeOtherSessions deletes all active sessions for userID except currentSessionID.
func (s *Service) RevokeOtherSessions(ctx context.Context, userID, currentSessionID uuid.UUID) (int64, error) {
	count, err := s.repo.DeleteOtherSessions(ctx, userID, currentSessionID)
	if err != nil {
		return 0, fmt.Errorf("delete other sessions: %w", err)
	}
	return count, nil
}

// CleanupExpiredSessions deletes expired sessions from storage.
func (s *Service) CleanupExpiredSessions(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredSessions(ctx)
}

func (s *Service) newSession(ctx context.Context, userID uuid.UUID, userAgent, ipAddress string) (*db.Session, string, error) {
	sessionID, err := uuid.NewV7()
	if err != nil {
		return nil, "", fmt.Errorf("generate session id: %w", err)
	}
	rawToken, tokenHash, err := GenerateSessionToken()
	if err != nil {
		return nil, "", err
	}

	now := s.now()
	sess := &db.Session{
		ID:         sessionID,
		UserID:     userID,
		TokenHash:  tokenHash,
		UserAgent:  truncateString(strings.TrimSpace(userAgent), maxUserAgentLen),
		IPAddress:  truncateString(strings.TrimSpace(ipAddress), maxIPAddressLen),
		CreatedAt:  now,
		LastUsedAt: now,
		ExpiresAt:  now.Add(s.sessionTTL),
	}

	if err := s.repo.CreateSession(ctx, sess); err != nil {
		return nil, "", fmt.Errorf("create session: %w", err)
	}

	return sess, rawToken, nil
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
