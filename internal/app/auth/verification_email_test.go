package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestVerificationEmail(t *testing.T) {
	msg := verificationEmail("new@example.org", "123456", 10*time.Minute)

	assert.Equal(t, "new@example.org", msg.To)
	assert.Equal(t, "Verify your Flood Response API account", msg.Subject)
	assert.Contains(t, msg.Body, "\n123456\n")
	assert.Contains(t, msg.Body, "expires in 10 minutes")
	assert.NotContains(t, msg.Body, "http")
}
