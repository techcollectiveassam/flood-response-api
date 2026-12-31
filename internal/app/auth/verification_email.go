package auth

// verificationEmail builds the email-verification message sent on
// registration (once email registration is enabled by the verification
// increment).
func verificationEmail(to string, link string) Message {
	body := "Hello,\n\n" +
		"Verify your email address by opening this link:\n" +
		link + "\n\n" +
		"This link expires in 24 hours.\n" +
		"If you did not create this account, ignore this email.\n"
	return Message{
		To:      to,
		Subject: "Verify your Flood Response API account",
		Body:    body,
	}
}
