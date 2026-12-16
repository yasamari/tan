package db

import "errors"

var (
	ErrNotFound             = errors.New("record not found")
	ErrUsernameTaken        = errors.New("username already taken")
	ErrRegistrationDisabled = errors.New("registration is disabled")
)
