package db

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	VariantKindThumbnail = "thumbnail"
	VariantKindPreview   = "preview"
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

// Image represents an uploaded original image stored on disk.
type Image struct {
	bun.BaseModel `bun:"table:images,alias:i"`

	ID               uuid.UUID `bun:",pk,type:uuid"`
	UserID           uuid.UUID `bun:",notnull,type:uuid"`
	OriginalFilename string    `bun:",notnull"`
	StoragePath      string    `bun:",notnull"`
	MimeType         string    `bun:",notnull"`
	SizeBytes        int64     `bun:",notnull"`
	SHA256           string    `bun:",notnull"`
	Width            *int      `bun:","`
	Height           *int      `bun:","`
	CreatedAt        time.Time `bun:",notnull,default:current_timestamp"`
}

// ImageVariant represents a generated image derivative (e.g. thumbnail or preview).
type ImageVariant struct {
	bun.BaseModel `bun:"table:image_variants,alias:iv"`

	ID          uuid.UUID `bun:",pk,type:uuid"`
	ImageID     uuid.UUID `bun:",notnull,type:uuid"`
	Kind        string    `bun:",notnull"`
	StoragePath string    `bun:",notnull"`
	MimeType    string    `bun:",notnull"`
	SizeBytes   int64     `bun:",notnull"`
	Width       int       `bun:",notnull"`
	Height      int       `bun:",notnull"`
	CreatedAt   time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt   time.Time `bun:",notnull,default:current_timestamp"`
}
