package auth

import (
	"errors"
	"time"
)

var (
	ErrInvalidCredentials = errors.New("invalid password")
	ErrUnauthorized       = errors.New("authentication required")
)

// LoginParams carries inputs for a single-password login.
type LoginParams struct {
	Password string
}

// AuthResult contains the signed session token and its expiry.
type AuthResult struct {
	RawToken  string
	ExpiresAt time.Time
}

// AuthenticatedSession represents a verified stateless session.
type AuthenticatedSession struct {
	ExpiresAt time.Time
}
