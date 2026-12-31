package auth

import (
	"context"
	"fmt"
	"net/smtp"
	"strconv"
	"strings"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
)

// Message is a single outgoing email. Mailers deliver it verbatim; what the
// email says (subject, body) is the caller's business.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Mailer sends email messages.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// LoggingMailer logs the message instead of sending mail. Used when no SMTP
// server is configured.
type LoggingMailer struct{}

func (LoggingMailer) Send(ctx context.Context, msg Message) error {
	if err := validateMessageHeaders("", msg); err != nil {
		return err
	}
	logging.FromContext(ctx).Info("email (log mailer)", "to", msg.To, "subject", msg.Subject, "body", msg.Body)
	return nil
}

func validateMessageHeaders(from string, msg Message) error {
	for _, value := range []string{from, msg.To, msg.Subject} {
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("invalid email header value")
		}
	}
	return nil
}

// SMTPMailer sends mail through a configured SMTP server (Mailpit locally, a
// real relay in deployed environments).
// shortcut: opportunistic STARTTLS only (Go's SendMail upgrades when the
// server offers it, otherwise continues in plain text) — require TLS for
// non-localhost hosts when a real provider is chosen.
type SMTPMailer struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

func (m SMTPMailer) Send(_ context.Context, msg Message) error {
	if err := validateMessageHeaders(m.From, msg); err != nil {
		return err
	}
	addr := m.Host + ":" + strconv.Itoa(m.Port)
	var auth smtp.Auth
	if m.Username != "" {
		auth = smtp.PlainAuth("", m.Username, m.Password, m.Host)
	}
	if err := smtp.SendMail(addr, auth, m.From, []string{msg.To}, buildMessage(m.From, msg)); err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	return nil
}

func buildMessage(from string, msg Message) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", msg.To)
	fmt.Fprintf(&b, "Subject: %s\r\n", msg.Subject)
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(msg.Body)
	return []byte(b.String())
}
