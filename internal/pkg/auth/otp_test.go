package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewOTPCodeIsSixDigits(t *testing.T) {
	for range 20 {
		code, err := NewOTPCode()
		require.NoError(t, err)
		require.Len(t, code, 6)
		for _, r := range code {
			assert.Contains(t, "0123456789", string(r))
		}
	}
}

func TestHashOTPIsBoundAndStable(t *testing.T) {
	hash := HashOTP("test-secret", "user@example.org", "123456")
	assert.Equal(t, hash, HashOTP("test-secret", "user@example.org", "123456"))
	assert.NotEqual(t, hash, HashOTP("test-secret", "other@example.org", "123456"))
	assert.NotEqual(t, hash, HashOTP("other-secret", "user@example.org", "123456"))
	assert.NotEqual(t, hash, HashOTP("test-secret", "user@example.org", "654321"))
	assert.Len(t, hash, 64)
}
