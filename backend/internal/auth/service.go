package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/yasamari/tan/backend/internal/config"
)

// Service implements single-password authentication with stateless signed cookies.
type Service struct {
	passwordHash string
	signer       *TokenSigner
	sessionTTL   time.Duration
	now          func() time.Time
}

// NewService constructs an authentication Service from auth configuration.
func NewService(cfg config.AuthConfig) (*Service, error) {
	if cfg.PasswordHash == "" {
		return nil, errors.New("password hash must not be empty")
	}
	if _, err := bcrypt.Cost([]byte(cfg.PasswordHash)); err != nil {
		return nil, fmt.Errorf("invalid TAN_PASSWORD_HASH: %w", err)
	}
	key := sha256.Sum256([]byte(cfg.PasswordHash))
	return &Service{
		passwordHash: cfg.PasswordHash,
		signer:       NewTokenSigner(key[:]),
		sessionTTL:   cfg.SessionTTL,
		now:          func() time.Time { return time.Now().UTC() },
	}, nil
}

// Login verifies the shared password and issues a signed session token.
func (s *Service) Login(_ context.Context, params LoginParams) (*AuthResult, error) {
	if params.Password == "" {
		return nil, ErrInvalidCredentials
	}
	ok, err := VerifyPassword(params.Password, s.passwordHash)
	if err != nil || !ok {
		return nil, ErrInvalidCredentials
	}
	rawToken, expiresAt := s.signer.Sign(s.now(), s.sessionTTL)
	return &AuthResult{RawToken: rawToken, ExpiresAt: expiresAt}, nil
}

// Authenticate verifies a raw signed cookie value.
func (s *Service) Authenticate(_ context.Context, rawToken string) (*AuthenticatedSession, error) {
	if rawToken == "" {
		return nil, ErrUnauthorized
	}
	expiresAt, err := s.signer.Verify(rawToken, s.now())
	if err != nil {
		return nil, ErrUnauthorized
	}
	return &AuthenticatedSession{ExpiresAt: expiresAt}, nil
}
