package auth

import (
	"strings"
	"testing"
)

func TestPasswordHasher_HashAndVerify(t *testing.T) {
	hasher, err := NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher() error = %v", err)
	}

	hash1, err := hasher.Hash("secret-anime-password")
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if !strings.HasPrefix(hash1, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("unexpected PHC hash format: %q", hash1)
	}

	hash2, err := hasher.Hash("secret-anime-password")
	if err != nil {
		t.Fatalf("second Hash() error = %v", err)
	}
	if hash1 == hash2 {
		t.Fatalf("expected unique salts for identical passwords")
	}

	ok, err := hasher.Verify("secret-anime-password", hash1)
	if err != nil || !ok {
		t.Fatalf("Verify(correct) = (%v, %v), want (true, nil)", ok, err)
	}

	ok, err = hasher.Verify("wrong-password", hash1)
	if err != nil || ok {
		t.Fatalf("Verify(wrong) = (%v, %v), want (false, nil)", ok, err)
	}
}

func TestPasswordHasher_MalformedHash(t *testing.T) {
	hasher, err := NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher() error = %v", err)
	}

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
		if ok || err == nil {
			t.Errorf("Verify(%q) = (%v, %v), want (false, non-nil error)", tc, ok, err)
		}
	}
}
