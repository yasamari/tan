package importer

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const credentialCipherDomain = "tan-import-credentials-v1:"

// ErrCredentialCipherUnavailable is returned when no encryption key material is configured.
var ErrCredentialCipherUnavailable = errors.New("credential encryption key is not configured (set TAN_SECRET_KEY or TAN_PASSWORD_HASH)")

// CredentialSecretPayload is the decrypted JSON payload stored inside import_credentials.encrypted_payload.
type CredentialSecretPayload struct {
	Cookie  string            `json:"cookie,omitempty"`
	Options map[string]string `json:"options,omitempty"`
}

// CredentialCipher encrypts and decrypts site credential payloads with AES-256-GCM.
type CredentialCipher struct {
	gcm cipher.AEAD
}

// NewCredentialCipher derives a 256-bit AES-GCM cipher from secretKey (preferred) or passwordHash.
// Returns nil, nil when neither is set (e.g. frontend-only or test instances that never touch credentials).
func NewCredentialCipher(secretKey, passwordHash string) (*CredentialCipher, error) {
	material := strings.TrimSpace(secretKey)
	if material == "" {
		material = strings.TrimSpace(passwordHash)
	}
	if material == "" {
		return nil, nil
	}
	key := sha256.Sum256([]byte(credentialCipherDomain + material))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &CredentialCipher{gcm: gcm}, nil
}

// Encrypt serializes and seals payload into nonce||ciphertext.
func (c *CredentialCipher) Encrypt(payload CredentialSecretPayload) ([]byte, error) {
	if c == nil || c.gcm == nil {
		return nil, ErrCredentialCipherUnavailable
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal credential payload: %w", err)
	}
	nonce := make([]byte, c.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return c.gcm.Seal(nonce, nonce, plain, nil), nil
}

// Decrypt authenticates and unseals a stored nonce||ciphertext blob.
func (c *CredentialCipher) Decrypt(blob []byte) (CredentialSecretPayload, error) {
	if c == nil || c.gcm == nil {
		return CredentialSecretPayload{}, ErrCredentialCipherUnavailable
	}
	ns := c.gcm.NonceSize()
	if len(blob) < ns {
		return CredentialSecretPayload{}, errors.New("corrupted credential payload: too short")
	}
	plain, err := c.gcm.Open(nil, blob[:ns], blob[ns:], nil)
	if err != nil {
		return CredentialSecretPayload{}, fmt.Errorf("decrypt credential payload: %w", err)
	}
	var payload CredentialSecretPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return CredentialSecretPayload{}, fmt.Errorf("unmarshal credential payload: %w", err)
	}
	if payload.Options == nil {
		payload.Options = map[string]string{}
	}
	return payload, nil
}
