package auth

import (
	"errors"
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

// Hasher abstracts password hashing and verification.
type Hasher interface {
	Hash(password string) (string, error)
	Verify(password, encodedHash string) (bool, error)
	VerifyDummy(password string)
}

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
