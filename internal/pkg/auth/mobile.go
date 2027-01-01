package auth

import "strings"

// NormalizeMobile canonicalizes an Indian mobile number to its 10-digit form
// (starting 6-9). Spaces, dashes, and parentheses are stripped; a +91 country
// code, a 91 prefix on a 12-digit number, or a leading 0 on an 11-digit
// number are removed. The second return value reports whether the input was
// a valid mobile number after normalization.
func NormalizeMobile(raw string) (string, bool) {
	s := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '(', ')':
			return -1
		}
		return r
	}, strings.TrimSpace(raw))

	switch {
	case strings.HasPrefix(s, "+91"):
		s = s[len("+91"):]
	case len(s) == 12 && strings.HasPrefix(s, "91"):
		s = s[2:]
	case len(s) == 11 && strings.HasPrefix(s, "0"):
		s = s[1:]
	}

	if len(s) != 10 || s[0] < '6' || s[0] > '9' {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", false
		}
	}
	return s, true
}
