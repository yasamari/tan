package auth

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPasswordHasher_HashAndVerify(t *testing.T) {
	hasher, err := NewPasswordHasher()
	require.NoError(t, err)

	hash1, err := hasher.Hash("secret-anime-password")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(hash1, "$argon2id$v=19$m=65536,t=3,p=4$"), "unexpected PHC hash format: %q", hash1)

	hash2, err := hasher.Hash("secret-anime-password")
	require.NoError(t, err)
	assert.NotEqual(t, hash1, hash2, "expected unique salts for identical passwords")

	ok, err := hasher.Verify("secret-anime-password", hash1)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = hasher.Verify("wrong-password", hash1)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestPasswordHasher_MalformedHash(t *testing.T) {
	hasher, err := NewPasswordHasher()
	require.NoError(t, err)

	cases := []string{
		"",
		"not-a-phc-hash",
		"$bcrypt$v=19$m=65536,t=3,p=4$salt$digest",
		"$argon2id$v=18$m=65536,t=3,p=4$c2FsdA$ZGlnZXN0",
		"$argon2id$v=19$m=0,t=3,p=4$c2FsdA$ZGlnZXN0",
		"$argon2id$v=19$m=65536,t=3,p=4$!!!$ZGlnZXN0",
	}

	for _, tc := range cases {
		ok, err := hasher.Verify("password", tc)
		assert.False(t, ok, "Verify(%q)", tc)
		assert.Error(t, err, "Verify(%q)", tc)
	}
}
