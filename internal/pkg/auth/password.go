package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Password length policy shared by login DTOs, registration, and bootstrap.
// The DTO binding tags mirror these values (validator tags cannot reference
// constants, so keep them in sync when changing).
const (
	MinPasswordLength = 12
	MaxPasswordLength = 1024
)

// Argon2id parameters (RFC 9106 second recommended profile: 64 MiB memory per
// hash/verify, so concurrent logins multiply this footprint).
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

// Upper bounds accepted when verifying a stored hash. They stop malformed or
// adversarial hashes from demanding unbounded work and from wrapping the
// uint32/uint8 parameters argon2.IDKey takes (which panics on zero).
const (
	maxArgonMemoryKiB = 256 * 1024
	maxArgonTime      = 10
	maxArgonThreads   = 16
	maxArgonSaltLen   = 64
	maxArgonKeyLen    = 64
)

var errPasswordRequired = errors.New("password is required")

func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errPasswordRequired
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash)), nil
}

func VerifyPassword(encodedHash, password string) bool {
	memory, timeCost, threads, salt, want, err := parsePasswordHash(encodedHash)
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func parsePasswordHash(encoded string) (memory, timeCost uint32, threads uint8, salt, hash []byte, err error) {
	invalid := errors.New("invalid password hash")
	parts := strings.Split(encoded, "$")
	// ["", "argon2id", "v=19", "m=...,t=...,p=...", salt, hash]
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" ||
		parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return 0, 0, 0, nil, nil, invalid
	}
	seen := make(map[string]bool, 3)
	for _, param := range strings.Split(parts[3], ",") {
		key, value, found := strings.Cut(param, "=")
		if !found || seen[key] {
			return 0, 0, 0, nil, nil, invalid
		}
		seen[key] = true
		switch key {
		case "m":
			parsed, parseErr := strconv.ParseUint(value, 10, 32)
			if parseErr != nil || parsed == 0 || parsed > maxArgonMemoryKiB {
				return 0, 0, 0, nil, nil, invalid
			}
			memory = uint32(parsed)
		case "t":
			parsed, parseErr := strconv.ParseUint(value, 10, 32)
			if parseErr != nil || parsed == 0 || parsed > maxArgonTime {
				return 0, 0, 0, nil, nil, invalid
			}
			timeCost = uint32(parsed)
		case "p":
			parsed, parseErr := strconv.ParseUint(value, 10, 8)
			if parseErr != nil || parsed == 0 || parsed > maxArgonThreads {
				return 0, 0, 0, nil, nil, invalid
			}
			threads = uint8(parsed)
		default:
			return 0, 0, 0, nil, nil, invalid
		}
	}
	if memory == 0 || timeCost == 0 || threads == 0 {
		return 0, 0, 0, nil, nil, invalid
	}
	salt, err = base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 || len(salt) > maxArgonSaltLen {
		return 0, 0, 0, nil, nil, invalid
	}
	hash, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 || len(hash) > maxArgonKeyLen {
		return 0, 0, 0, nil, nil, invalid
	}
	return memory, timeCost, threads, salt, hash, nil
}
