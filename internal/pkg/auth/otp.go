package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
)

// NewOTPCode returns a random zero-padded 6-digit code.
func NewOTPCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("generate OTP code: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// HashOTP returns the hex HMAC-SHA256 of code, bound to binding (e.g. the
// email address the code was issued for) and keyed by secret. A 6-digit code
// is brute-forceable under a plain hash, so storage must be keyed and the
// binding prevents a code issued for one address being used for another.
func HashOTP(secret string, binding string, code string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(binding))
	mac.Write([]byte{0})
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}
