package auth

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewOpaqueTokenReturnsRandomTokenAndHash(t *testing.T) {
	token, hash, err := NewOpaqueToken()
	require.NoError(t, err)

	raw, err := base64.RawURLEncoding.DecodeString(token)
	require.NoError(t, err)
	assert.Len(t, raw, opaqueTokenBytes)
	assert.Equal(t, HashOpaqueToken(token), hash)
	assert.NotEqual(t, token, hash)

	otherToken, otherHash, err := NewOpaqueToken()
	require.NoError(t, err)
	assert.NotEqual(t, token, otherToken)
	assert.NotEqual(t, hash, otherHash)
}

func TestHashOpaqueTokenMatchesSHA256Hex(t *testing.T) {
	assert.Equal(t,
		"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
		HashOpaqueToken("hello"),
	)
}
