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

const (
	sessionTouchInterval = 5 * time.Minute
	maxUserAgentLen      = 512
	maxIPAddressLen      = 64
)

// Service implements user authentication and session management workflows.
type Service struct {
	repo              db.AuthRepository
	hasher            Hasher
	sessionTTL        time.Duration
	allowRegistration bool
	now               func() time.Time
}

// NewService constructs an authentication Service.
func NewService(repo db.AuthRepository, hasher Hasher, sessionTTL time.Duration, allowRegistration bool) *Service {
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
