package mailer

import (
	"context"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
)

// LoggingMailer logs the message instead of sending mail. Used when
// MAILER_TYPE=logging.
type LoggingMailer struct{}

func (LoggingMailer) Send(ctx context.Context, msg Message) error {
	if err := validateMessageHeaders("", msg); err != nil {
		return err
	}
	logging.FromContext(ctx).Info("email (log mailer)", "to", msg.To, "subject", msg.Subject, "body", msg.Body)
	return nil
}
