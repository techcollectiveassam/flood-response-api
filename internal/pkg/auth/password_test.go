package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	require.NoError(t, err)
	assert.NotContains(t, hash, "correct horse battery staple")
	assert.True(t, VerifyPassword(hash, "correct horse battery staple"))
	assert.False(t, VerifyPassword(hash, "wrong password"))
}

func TestHashPasswordUsesRandomSalt(t *testing.T) {
	first, err := HashPassword("same password")
	require.NoError(t, err)
	second, err := HashPassword("same password")
	require.NoError(t, err)
	assert.NotEqual(t, first, second)
}

func TestHashPasswordRejectsEmpty(t *testing.T) {
	_, err := HashPassword("")
	assert.Error(t, err)
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	assert.False(t, VerifyPassword("not-a-hash", "password"))
	assert.False(t, VerifyPassword("", "password"))
	assert.False(t, VerifyPassword("$argon2id$v=19$m=65536,t=3,p=4$bad$bad", "password"))
}

// Malformed parameters must return false, never panic inside argon2.IDKey
// (zero/wrapped time or threads) or demand unbounded memory.
func TestVerifyPasswordRejectsAdversarialParameters(t *testing.T) {
	cases := map[string]string{
		"wrong version":       "$argon2id$v=18$m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"threads overflow":    "$argon2id$v=19$m=65536,t=3,p=256$c2FsdA$aGFzaA",
		"time overflow":       "$argon2id$v=19$m=65536,t=4294967296,p=4$c2FsdA$aGFzaA",
		"trailing garbage":    "$argon2id$v=19$m=65536abc,t=3,p=4$c2FsdA$aGFzaA",
		"empty salt and hash": "$argon2id$v=19$m=65536,t=3,p=4$$",
		"empty hash":          "$argon2id$v=19$m=65536,t=3,p=4$c2FsdA$",
		"unknown parameter":   "$argon2id$v=19$m=65536,t=3,p=4,x=1$c2FsdA$aGFzaA",
		"duplicate parameter": "$argon2id$v=19$m=65536,m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"missing leading $":   "argon2id$v=19$m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"memory over bound":   "$argon2id$v=19$m=4294967295,t=3,p=4$c2FsdA$aGFzaA",
	}
	for name, hash := range cases {
		t.Run(name, func(t *testing.T) {
			assert.False(t, VerifyPassword(hash, "password"))
		})
	}
}
