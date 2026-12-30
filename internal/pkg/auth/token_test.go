package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testJWTSecret = "test-jwt-secret-for-auth-tests-0123456789"

func TestTokenIssueAndParse(t *testing.T) {
	tokens := NewTokenService(testJWTSecret, time.Minute)
	token, err := tokens.Issue(42)
	require.NoError(t, err)

	principal, err := tokens.Parse(token)
	require.NoError(t, err)
	assert.Equal(t, int64(42), principal.UserID)
}

func TestTokenParseRejectsWrongSecret(t *testing.T) {
	token, err := NewTokenService(testJWTSecret, time.Minute).Issue(42)
	require.NoError(t, err)

	_, err = NewTokenService("other-jwt-secret-for-auth-tests-0123456789", time.Minute).Parse(token)
	assert.True(t, errors.Is(err, ErrInvalidToken))
}

func TestTokenParseRejectsExpired(t *testing.T) {
	tokens := NewTokenService(testJWTSecret, time.Minute)
	claims := jwt.RegisteredClaims{
		Subject:   "42",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
	require.NoError(t, err)

	_, err = tokens.Parse(token)
	assert.True(t, errors.Is(err, ErrInvalidToken))
}

func TestTokenParseRejectsGarbageAndInvalidSubject(t *testing.T) {
	tokens := NewTokenService(testJWTSecret, time.Minute)

	_, err := tokens.Parse("not-a-token")
	assert.True(t, errors.Is(err, ErrInvalidToken))

	token, err := tokens.Issue(0)
	require.NoError(t, err)
	_, err = tokens.Parse(token)
	assert.True(t, errors.Is(err, ErrInvalidToken))
}

func TestTokenParseRejectsMissingExpiration(t *testing.T) {
	tokens := NewTokenService(testJWTSecret, time.Minute)
	claims := jwt.RegisteredClaims{Subject: "42"}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
	require.NoError(t, err)

	_, err = tokens.Parse(token)
	assert.True(t, errors.Is(err, ErrInvalidToken))
}

func TestTokenParseRejectsNoneAlgorithm(t *testing.T) {
	tokens := NewTokenService(testJWTSecret, time.Minute)
	claims := jwt.RegisteredClaims{
		Subject:   "42",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)

	_, err = tokens.Parse(token)
	assert.True(t, errors.Is(err, ErrInvalidToken))
}

func TestNewTokenServiceRejectsShortSecretOrSubSecondTTL(t *testing.T) {
	assert.Panics(t, func() { NewTokenService("", time.Minute) })
	assert.Panics(t, func() { NewTokenService("short", time.Minute) })
	assert.Panics(t, func() { NewTokenService(testJWTSecret, 500*time.Millisecond) })
}
