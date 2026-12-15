package db

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// User represents a persisted user account.
type User struct {
	bun.BaseModel `bun:"table:users,alias:u"`

	ID           uuid.UUID `bun:",pk,type:uuid"`
	Username     string    `bun:",notnull"`
	PasswordHash string    `bun:",notnull"`
	Role         string    `bun:",notnull"`
	CreatedAt    time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt    time.Time `bun:",notnull,default:current_timestamp"`
}

// Session represents a persisted browser authentication session.
type Session struct {
	bun.BaseModel `bun:"table:sessions,alias:s"`

	ID         uuid.UUID `bun:",pk,type:uuid"`
	UserID     uuid.UUID `bun:",notnull,type:uuid"`
	TokenHash  []byte    `bun:",notnull"`
	UserAgent  string    `bun:",notnull"`
	IPAddress  string    `bun:",notnull"`
	CreatedAt  time.Time `bun:",notnull,default:current_timestamp"`
	LastUsedAt time.Time `bun:",notnull,default:current_timestamp"`
	ExpiresAt  time.Time `bun:",notnull"`
	User       *User     `bun:"rel:belongs-to,join:user_id=id"`
}
