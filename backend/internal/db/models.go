package db

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	VariantKindThumbnail = "thumbnail"
	VariantKindPreview   = "preview"

	TagCategoryGeneral   = "general"
	TagCategoryCharacter = "character"
	TagCategoryCopyright = "copyright"
	TagCategoryStyle     = "style"
	TagCategoryArtist    = "artist"
	TagCategoryMeta      = "meta"
	TagCategoryRating    = "rating"

	TagSourceAuto          = "auto"
	TagSourceManualAdded   = "manual_added"
	TagSourceManualRemoved = "manual_removed"
)

// AllTagCategories lists every supported Danbooru/tagger tag category.
var AllTagCategories = []string{
	TagCategoryGeneral,
	TagCategoryCharacter,
	TagCategoryCopyright,
	TagCategoryStyle,
	TagCategoryArtist,
	TagCategoryMeta,
	TagCategoryRating,
}

// IsValidTagCategory reports whether category is a recognized Danbooru/tagger tag category.
func IsValidTagCategory(category string) bool {
	switch category {
	case TagCategoryGeneral,
		TagCategoryCharacter,
		TagCategoryCopyright,
		TagCategoryStyle,
		TagCategoryArtist,
		TagCategoryMeta,
		TagCategoryRating:
		return true
	default:
		return false
	}
}

// Image represents an uploaded original image stored on disk.
type Image struct {
	bun.BaseModel `bun:"table:images,alias:i"`

	ID               uuid.UUID `bun:",pk,type:uuid"`
	OriginalFilename string    `bun:",notnull"`
	StoragePath      string    `bun:",notnull"`
	MimeType         string    `bun:",notnull"`
	SizeBytes        int64     `bun:",notnull"`
	SHA256           string    `bun:",notnull"`
	Width            *int      `bun:","`
	Height           *int      `bun:","`
	ThumbHash        *string    `bun:"thumbhash"`
	CreatedAt        time.Time  `bun:",notnull,default:current_timestamp"`
	DeletedAt        *time.Time `bun:"deleted_at"`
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

// Tag represents a canonical Danbooru-style tag record.
type Tag struct {
	bun.BaseModel `bun:"table:tags,alias:t"`

	ID        int64     `bun:",pk,autoincrement"`
	Name      string    `bun:",notnull"`
	Category  string    `bun:",notnull"`
	CreatedAt time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt time.Time `bun:",notnull,default:current_timestamp"`
}

// ImageTag represents a per-image tag assignment or manual suppression tombstone.
type ImageTag struct {
	bun.BaseModel `bun:"table:image_tags,alias:it"`

	ImageID    uuid.UUID `bun:",pk,type:uuid"`
	TagID      int64     `bun:",pk"`
	Source     string    `bun:",notnull"`
	Confidence *float32  `bun:","`
	CreatedAt  time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt  time.Time `bun:",notnull,default:current_timestamp"`
}

// ImageTagWithDetails represents an active tag attached to an image along with its metadata.
type ImageTagWithDetails struct {
	TagID        int64             `json:"tag_id" bun:"tag_id"`
	Name         string            `json:"name" bun:"name"`
	Category     string            `json:"category" bun:"category"`
	Source       string            `json:"source" bun:"source"`
	Confidence   *float32          `json:"confidence,omitempty" bun:"confidence"`
	Translations map[string]string `json:"translations,omitempty" bun:"translations,type:jsonb"`
	CreatedAt    time.Time         `json:"created_at" bun:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at" bun:"updated_at"`
}

// ImageEmbedding represents a stored dense feature embedding for similarity search.
type ImageEmbedding struct {
	bun.BaseModel `bun:"table:image_embeddings,alias:ie"`

	ImageID   uuid.UUID `bun:",pk,type:uuid"`
	ModelID   string    `bun:",notnull"`
	Embedding string    `bun:",notnull,type:vector(1024)"`
	CreatedAt time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt time.Time `bun:",notnull,default:current_timestamp"`
}

// VectorIndexState tracks the current VectorChord index configuration and row count at rebuild time.
type VectorIndexState struct {
	bun.BaseModel `bun:"table:vector_index_state,alias:vis"`

	IndexName       string    `bun:",pk"`
	TableName       string    `bun:",notnull"`
	Lists           []int     `bun:",array,notnull"`
	Probes          string    `bun:",notnull"`
	IndexedRowCount int64     `bun:",notnull"`
	LastRebuiltAt   time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt       time.Time `bun:",notnull,default:current_timestamp"`
}

// AppSetting stores a globally shared JSON configuration document keyed by domain.
type AppSetting struct {
	bun.BaseModel `bun:"table:app_settings,alias:as"`

	Key       string          `bun:",pk"`
	Value     json.RawMessage `bun:",notnull,type:jsonb"`
	UpdatedAt time.Time       `bun:",notnull,default:current_timestamp"`
}
