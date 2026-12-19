package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

var errInvalidToken = errors.New("invalid session token")

// TokenSigner creates and verifies stateless HMAC-signed session tokens.
type TokenSigner struct {
	key []byte
}

// NewTokenSigner constructs a TokenSigner using a copy of key.
func NewTokenSigner(key []byte) *TokenSigner {
	cp := append([]byte(nil), key...)
	return &TokenSigner{key: cp}
}

// Sign issues a signed token expiring after ttl from now.
func (s *TokenSigner) Sign(now time.Time, ttl time.Duration) (string, time.Time) {
	expiresAt := now.UTC().Add(ttl).Truncate(time.Second)
	payload := base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(expiresAt.Unix(), 10)))
	sig := s.sign(payload)
	return payload + "." + sig, expiresAt
}

// Verify validates token signature and expiry, returning the token expiration time.
func (s *TokenSigner) Verify(token string, now time.Time) (time.Time, error) {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sig == "" {
		return time.Time{}, errInvalidToken
	}
	expectedSig := s.sign(payload)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedSig)) != 1 {
		return time.Time{}, errInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return time.Time{}, errInvalidToken
	}
	unixSec, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return time.Time{}, errInvalidToken
	}
	expiresAt := time.Unix(unixSec, 0).UTC()
	if !expiresAt.After(now.UTC()) {
		return time.Time{}, errInvalidToken
	}
	return expiresAt, nil
}

func (s *TokenSigner) sign(payload string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
