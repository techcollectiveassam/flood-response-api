package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildMessage(t *testing.T) {
	msg := Message{To: "new@example.org", Subject: "Hello", Body: "Body text\n"}
	raw := string(buildMessage("no-reply@flood-response-api", msg))

	assert.Contains(t, raw, "From: no-reply@flood-response-api\r\n")
	assert.Contains(t, raw, "To: new@example.org\r\n")
	assert.Contains(t, raw, "Subject: Hello\r\n")
	assert.Contains(t, raw, "\r\n\r\nBody text\n")
}

func TestVerificationEmail(t *testing.T) {
	msg := verificationEmail("new@example.org", "http://localhost:3000/verify-email?token=abc123")

	assert.Equal(t, "new@example.org", msg.To)
	assert.Equal(t, "Verify your Flood Response API account", msg.Subject)
	assert.Contains(t, msg.Body, "http://localhost:3000/verify-email?token=abc123")
	assert.Contains(t, msg.Body, "expires in 24 hours")
}

func TestLoggingMailerReturnsNil(t *testing.T) {
	err := LoggingMailer{}.Send(context.Background(), Message{To: "new@example.org", Subject: "Hi", Body: "Body"})
	require.NoError(t, err)
}

func TestSMTPMailerRejectsHeaderInjection(t *testing.T) {
	mailer := SMTPMailer{Host: "127.0.0.1", Port: 2525, From: "no-reply@flood-response-api"}
	msg := Message{To: "new@example.org", Subject: "Hi\r\nBcc: victim@example.org", Body: "Body"}
	require.Error(t, mailer.Send(context.Background(), msg))
}
