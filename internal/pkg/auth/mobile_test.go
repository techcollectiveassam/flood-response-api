package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizeMobile(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{name: "plain 10 digit", raw: "9876543210", want: "9876543210", ok: true},
		{name: "plus country code", raw: "+919876543210", want: "9876543210", ok: true},
		{name: "plus country code with spaces", raw: "+91 98765 43210", want: "9876543210", ok: true},
		{name: "91 prefix 12 digit", raw: "919876543210", want: "9876543210", ok: true},
		{name: "leading zero 11 digit", raw: "09876543210", want: "9876543210", ok: true},
		{name: "dashes and parens", raw: "(987) 654-3210", want: "9876543210", ok: true},
		{name: "10 digit starting with 91 is kept whole", raw: "9198765432", want: "9198765432", ok: true},
		{name: "letters", raw: "abc-def", ok: false},
		{name: "too short", raw: "12345", ok: false},
		{name: "starts with 1", raw: "1234567890", ok: false},
		{name: "starts with 0 after strip too short", raw: "0123456789", ok: false},
		{name: "empty", raw: "", ok: false},
		{name: "only spaces", raw: "   ", ok: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := NormalizeMobile(tc.raw)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}
