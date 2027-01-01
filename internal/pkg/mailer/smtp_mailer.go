package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"time"
)

// defaultSMTPTimeout bounds a whole SMTP conversation (dial through quit)
// when SMTPMailer.Timeout is unset.
const defaultSMTPTimeout = 15 * time.Second

// SMTPMailer sends mail through a configured SMTP server (Mailpit locally, a
// real relay in deployed environments). STARTTLS with certificate and hostname
// validation is required unless AllowPlaintext is explicitly enabled for local
// development.
type SMTPMailer struct {
	Host           string
	Port           int
	Username       string
	Password       string
	From           string
	AllowPlaintext bool
	// Timeout bounds the whole conversation; zero means defaultSMTPTimeout.
	Timeout time.Duration
}

func (m SMTPMailer) Send(ctx context.Context, msg Message) error {
	if err := validateMessageHeaders(m.From, msg); err != nil {
		return err
	}
	timeout := m.Timeout
	if timeout <= 0 {
		timeout = defaultSMTPTimeout
	}
	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}

	addr := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("send email: %w", err)
	}

	client, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("send email: %w", err)
		}
	} else if !m.AllowPlaintext {
		return fmt.Errorf("send email: server does not support STARTTLS")
	}
	if m.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", m.Username, m.Password, m.Host)); err != nil {
			return fmt.Errorf("send email: %w", err)
		}
	}
	if err := client.Mail(m.From); err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	if err := client.Rcpt(msg.To); err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	if _, err := writer.Write(buildMessage(m.From, msg)); err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	return nil
}
