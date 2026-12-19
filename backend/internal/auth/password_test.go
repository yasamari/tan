package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestVerifyPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret-anime-password"), bcrypt.MinCost)
	require.NoError(t, err)

	ok, err := VerifyPassword("secret-anime-password", string(hash))
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = VerifyPassword("wrong-password", string(hash))
	require.NoError(t, err)
	assert.False(t, ok)

	ok, err = VerifyPassword("password", "not-a-bcrypt-hash")
	assert.False(t, ok)
	assert.Error(t, err)
}
