package auth

import (
	"fmt"
	"time"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/mailer"
)

// verificationEmail builds the email-verification message sent on
// registration when an email is supplied. It carries only a short-lived
// code, never a link, so no frontend route needs to exist to redeem it.
func verificationEmail(to string, code string, ttl time.Duration) mailer.Message {
	body := "Hello,\n\n" +
		"Your Flood Response API verification code is:\n" +
		code + "\n\n" +
		fmt.Sprintf("This code expires in %d minutes.\n", ttl/time.Minute) +
		"If you did not create this account, ignore this email.\n"
	return mailer.Message{
		To:      to,
		Subject: "Verify your Flood Response API account",
		Body:    body,
	}
}
