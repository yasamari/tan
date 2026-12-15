package auth

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	UsernameMinLen = 3
	UsernameMaxLen = 32
	PasswordMinLen = 8
	PasswordMaxLen = 128
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,31}$`)

// FieldError describes a validation error tied to a specific input field.
type FieldError struct {
	Field   string
	Message string
}

// ValidationError aggregates one or more field-level validation failures.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	if len(e.Fields) == 0 {
		return "validation failed"
	}
	return fmt.Sprintf("%s: %s", e.Fields[0].Field, e.Fields[0].Message)
}

// NormalizeUsername trims surrounding whitespace from a username.
func NormalizeUsername(raw string) string {
	return strings.TrimSpace(raw)
}

// ValidateUsername checks username length and allowed characters.
func ValidateUsername(username string) *FieldError {
	if len(username) < UsernameMinLen || len(username) > UsernameMaxLen {
		return &FieldError{
			Field:   "username",
			Message: fmt.Sprintf("Username must be between %d and %d characters", UsernameMinLen, UsernameMaxLen),
		}
	}
	if !usernamePattern.MatchString(username) {
		return &FieldError{
			Field:   "username",
			Message: "Username must start with a letter or digit and use only letters, digits, '.', '_', or '-'",
		}
	}
	return nil
}

// ValidatePassword checks password length bounds.
func ValidatePassword(field, password string) *FieldError {
	runes := utf8.RuneCountInString(password)
	if runes < PasswordMinLen {
		return &FieldError{
			Field:   field,
			Message: fmt.Sprintf("Password must be at least %d characters", PasswordMinLen),
		}
	}
	if len(password) > PasswordMaxLen {
		return &FieldError{
			Field:   field,
			Message: fmt.Sprintf("Password must be at most %d bytes", PasswordMaxLen),
		}
	}
	return nil
}
