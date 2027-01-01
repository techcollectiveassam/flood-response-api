package mailer

import (
	"bufio"
	"context"
	"net"
	"strconv"
	"strings"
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
		Username: "mailer", Password: "s3cret", From: "flood@example.org", AllowPlaintext: true,
	}).(SMTPMailer)
	require.True(t, ok)
	assert.Equal(t, SMTPMailer{
		Host: "smtp.example.org", Port: 2525, Username: "mailer", Password: "s3cret", From: "flood@example.org", AllowPlaintext: true,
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
	require.ErrorContains(t, mailer.Send(context.Background(), msg), "invalid email header value")
}

// fakeSMTPServer accepts one SMTP session without advertising STARTTLS.
func fakeSMTPServer(t *testing.T) (int, <-chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { listener.Close() })

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		readLine := func() string {
			line, _ := r.ReadString('\n')
			return line
		}
		write := func(s string) {
			_, _ = w.WriteString(s)
			_ = w.Flush()
		}

		write("220 localhost ESMTP\r\n")
		if !strings.HasPrefix(readLine(), "EHLO ") {
			return
		}
		write("250-localhost\r\n250 AUTH PLAIN LOGIN\r\n")
		for {
			command := readLine()
			if command == "" {
				return
			}
			upper := strings.ToUpper(command)
			switch {
			case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
				write("250 OK\r\n")
			case strings.HasPrefix(upper, "DATA"):
				write("354 End data with <CR><LF>.<CR><LF>\r\n")
				for {
					dataLine := readLine()
					if dataLine == ".\r\n" || dataLine == "" {
						break
					}
				}
				write("250 OK\r\n")
			case strings.HasPrefix(upper, "QUIT"):
				write("221 Bye\r\n")
				return
			default:
				write("250 OK\r\n")
			}
		}
	}()

	_, portString, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(portString)
	require.NoError(t, err)
	return port, done
}

func TestSMTPMailerRequiresSTARTTLS(t *testing.T) {
	port, done := fakeSMTPServer(t)
	mailer := SMTPMailer{Host: "127.0.0.1", Port: port, From: "no-reply@flood-response-api", Timeout: time.Second}
	err := mailer.Send(context.Background(), Message{To: "new@example.org", Subject: "Hi", Body: "Body"})
	require.ErrorContains(t, err, "STARTTLS")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("fake SMTP server did not finish")
	}
}

func TestSMTPMailerAllowsPlaintextWhenConfigured(t *testing.T) {
	port, done := fakeSMTPServer(t)
	mailer := SMTPMailer{Host: "127.0.0.1", Port: port, From: "no-reply@flood-response-api", AllowPlaintext: true, Timeout: time.Second}
	require.NoError(t, mailer.Send(context.Background(), Message{To: "new@example.org", Subject: "Hi", Body: "Body"}))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("fake SMTP server did not finish")
	}
}
