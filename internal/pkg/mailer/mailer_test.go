package mailer

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/config"
)

func TestBuildMessage(t *testing.T) {
	msg := Message{To: "new@example.org", Subject: "Hello", Body: "Body text\n"}
	raw := string(buildMessage("no-reply@flood-response-api", msg))

	assert.Contains(t, raw, "From: no-reply@flood-response-api\r\n")
	assert.Contains(t, raw, "To: new@example.org\r\n")
	assert.Contains(t, raw, "Subject: Hello\r\n")
	assert.Contains(t, raw, "\r\n\r\nBody text\n")
}

func TestNewMailerSelectsByType(t *testing.T) {
	assert.IsType(t, LoggingMailer{}, NewMailer(config.MailerConfig{Type: config.MailerLogging}))
	assert.IsType(t, LoggingMailer{}, NewMailer(config.MailerConfig{}))

	smtpMailer, ok := NewMailer(config.MailerConfig{
		Type: config.MailerSMTP, Host: "smtp.example.org", Port: 2525,
		Username: "mailer", Password: "s3cret", From: "flood@example.org",
	}).(SMTPMailer)
	require.True(t, ok)
	assert.Equal(t, SMTPMailer{
		Host: "smtp.example.org", Port: 2525, Username: "mailer", Password: "s3cret", From: "flood@example.org",
	}, smtpMailer)
}

func TestLoggingMailerReturnsNil(t *testing.T) {
	err := LoggingMailer{}.Send(context.Background(), Message{To: "new@example.org", Subject: "Hi", Body: "Body"})
	require.NoError(t, err)
}

func TestSMTPMailerTimesOutOnSilentServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer conn.Close() // never speaks SMTP; held until test ends
		}
	}()

	_, portStr, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)

	mailer := SMTPMailer{Host: "127.0.0.1", Port: port, From: "no-reply@flood-response-api", Timeout: 100 * time.Millisecond}
	start := time.Now()
	err = mailer.Send(context.Background(), Message{To: "new@example.org", Subject: "Hi", Body: "Body"})
	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestSMTPMailerRejectsHeaderInjection(t *testing.T) {
	mailer := SMTPMailer{Host: "127.0.0.1", Port: 2525, From: "no-reply@flood-response-api"}
	msg := Message{To: "new@example.org", Subject: "Hi\r\nBcc: victim@example.org", Body: "Body"}
	require.Error(t, mailer.Send(context.Background(), msg))
}
