// Package mailer sends email messages. Transports are selected by
// MAILER_TYPE (see config.MailerConfig); callers depend only on the Mailer
// interface, never on a concrete transport.
package mailer

import (
	"context"
	"fmt"
	"strings"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/config"
)

// NewMailer builds the Mailer selected by MAILER_TYPE (validated in config).
func NewMailer(cfg config.MailerConfig) Mailer {
	if cfg.Type == config.MailerSMTP {
		return SMTPMailer{
			Host:           cfg.Host,
			Port:           cfg.Port,
			Username:       cfg.Username,
			Password:       cfg.Password,
			From:           cfg.From,
			AllowPlaintext: cfg.AllowPlaintext,
		}
	}
	return LoggingMailer{}
}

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

func validateMessageHeaders(from string, msg Message) error {
	for _, value := range []string{from, msg.To, msg.Subject} {
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("invalid email header value")
		}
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
