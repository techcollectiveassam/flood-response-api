package auth

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID           int64
	Email        string
	Mobile       string
	PasswordHash string
	IsActive     bool
	DeletedAt    *time.Time
	VerifiedAt   *time.Time
	VerifiedVia  *string
	VerifiedBy   *int64
}

type EmailVerificationToken struct {
	ID        int64
	UserID    *int64
	Email     string
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	Attempts  int32
	CreatedAt time.Time
}

type RefreshToken struct {
	ID        int64
	UserID    int64
	SessionID uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
}
