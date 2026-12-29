package auth

import "time"

type User struct {
	ID              int64
	Email           string
	Mobile          string
	PasswordHash    string
	IsActive        bool
	DeletedAt       *time.Time
	EmailVerifiedAt *time.Time
}
