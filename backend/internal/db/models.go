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

	TagSourceAuto        = "auto"
	TagSourceClassifier  = "classifier"
	TagSourceMetadata    = "metadata"
	TagSourceManualAdded = "manual_added"

	DeletedReasonManual                = "manual"
	DeletedReasonValidationReal        = "validation_real"
	DeletedReasonValidationNotPainting = "validation_not_painting"

	ValidationDecisionPassed              = "passed"
	ValidationDecisionRejectedReal        = "rejected_real"
	ValidationDecisionRejectedNotPainting = "rejected_not_painting"

	ImportTriggerManualURL    = "manual_url"
	ImportTriggerPeriodic     = "periodic"
	ImportTriggerManualSource = "manual_source"

	ImportStatusQueued    = "queued"
	ImportStatusRunning   = "running"
	ImportStatusCompleted = "completed"
	ImportStatusPartial   = "partial"
	ImportStatusFailed    = "failed"
	ImportStatusCancelled = "cancelled"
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

// Image represents an uploaded or imported content-addressed original image stored on disk.
type Image struct {
	bun.BaseModel `bun:"table:images,alias:i"`

	ID                 uuid.UUID  `bun:",pk,type:uuid"`
	OriginalFilename   string     `bun:",notnull"`
	StoragePath        string     `bun:",notnull"`
	MimeType           string     `bun:",notnull"`
	SizeBytes          int64      `bun:",notnull"`
	SHA256             string     `bun:",notnull"`
	Width              *int       `bun:","`
	Height             *int       `bun:","`
	ThumbHash          *string    `bun:"thumbhash"`
	ImportRunID        *uuid.UUID `bun:"import_run_id,type:uuid"`
	ImportSourceID     *uuid.UUID `bun:"import_source_id,type:uuid"`
	EnableRealCls      *bool      `bun:"enable_real_cls"`
	PostedAt           *time.Time `bun:"posted_at"`
	FavoritedAt        *time.Time `bun:"favorited_at"`
	CreatedAt          time.Time  `bun:",notnull,default:current_timestamp"`
	DeletedAt          *time.Time `bun:"deleted_at"`
	DeletedReason      *string    `bun:"deleted_reason"`
	ValidationOverride bool       `bun:"validation_override,notnull,default:false"`
}

// ImagePostLink associates a content-addressed image with an external source post and page position.
type ImagePostLink struct {
	bun.BaseModel `bun:"table:image_posts,alias:ip"`

	ImageID        uuid.UUID `bun:"image_id,pk,type:uuid"`
	PostID         uuid.UUID `bun:"post_id,pk,type:uuid"`
	PageIndex      int       `bun:"page_index,notnull,default:0"`
	SourceMediaURL *string   `bun:"source_media_url"`
	CreatedAt      time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// ImagePostDetail bundles one linked post, its page index for this image, and its sibling pages.
type ImagePostDetail struct {
	Post           Post
	PageIndex      int
	SourceMediaURL *string
	Pages          []PostPageSummary
}

// Author represents a normalized external creator account on a source site,
// optionally linked to a canonical artist tag so handle changes do not split tags.
type Author struct {
	bun.BaseModel `bun:"table:authors,alias:a"`

	ID         uuid.UUID `bun:",pk,type:uuid"`
	Site       string    `bun:",notnull"`
	ExternalID string    `bun:"external_id,notnull"`
	Name       *string   `bun:"name"`
	Handle     *string   `bun:"handle"`
	URL        *string   `bun:"url"`
	TagID      *int64    `bun:"tag_id"`
	CreatedAt  time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt  time.Time `bun:",notnull,default:current_timestamp"`
}

// Post represents an external source post grouping one or more imported images.
type Post struct {
	bun.BaseModel `bun:"table:posts,alias:p"`

	ID          uuid.UUID       `bun:",pk,type:uuid"`
	Site        string          `bun:",notnull"`
	ExternalID  string          `bun:"external_id,notnull"`
	SourceURL   string          `bun:"source_url,notnull"`
	Title       *string         `bun:"title"`
	Caption     *string         `bun:"caption"`
	AuthorID    *uuid.UUID      `bun:"author_id,type:uuid"`
	Author      *Author         `bun:"rel:belongs-to,join:author_id=id"`
	PostedAt    *time.Time      `bun:"posted_at"`
	RawMetadata json.RawMessage `bun:"raw_metadata,notnull,type:jsonb"`
	CreatedAt   time.Time       `bun:",notnull,default:current_timestamp"`
	UpdatedAt   time.Time       `bun:",notnull,default:current_timestamp"`
}

// DeletedBlob is a transactional outbox row tracking a storage blob pending filesystem removal.
type DeletedBlob struct {
	bun.BaseModel `bun:"table:deleted_blobs,alias:dbq"`

	StoragePath string    `bun:"storage_path,pk"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// PostPageSummary identifies one active image page within a multi-image post.
type PostPageSummary struct {
	ID          uuid.UUID  `bun:"id"`
	PageIndex   int        `bun:"page_index"`
	ThumbHash   *string    `bun:"thumbhash"`
	Width       *int       `bun:"width"`
	Height      *int       `bun:"height"`
	Rating      *string    `bun:"rating"`
	FavoritedAt *time.Time `bun:"favorited_at"`
}

// ImageValidation stores pre-stage anime_real_cls and anime_classification results for an image.
type ImageValidation struct {
	bun.BaseModel `bun:"table:image_validations,alias:ivl"`

	ImageID        uuid.UUID       `bun:"image_id,pk,type:uuid"`
	RealClsModelID *string         `bun:"real_cls_model_id"`
	RealClsLabel   *string         `bun:"real_cls_label"`
	RealClsScore   *float32        `bun:"real_cls_score"`
	ClsModelID     *string         `bun:"cls_model_id"`
	ClsLabel       *string         `bun:"cls_label"`
	ClsScore       *float32        `bun:"cls_score"`
	ClsScores      json.RawMessage `bun:"cls_scores,notnull,type:jsonb"`
	Decision       string          `bun:"decision,notnull"`
	EvaluatedAt    time.Time       `bun:"evaluated_at,notnull,default:current_timestamp"`
	UpdatedAt      time.Time       `bun:"updated_at,notnull,default:current_timestamp"`
}

// ImportCredential stores an AES-256-GCM encrypted site credential profile (cookie and/or extractor options).
type ImportCredential struct {
	bun.BaseModel `bun:"table:import_credentials,alias:icred"`

	ID               uuid.UUID `bun:",pk,type:uuid"`
	Name             string    `bun:",notnull"`
	Site             string    `bun:",notnull"`
	HasCookie        bool      `bun:"has_cookie,notnull,default:false"`
	OptionKeys       []string  `bun:"option_keys,array,notnull,default:'{}'"`
	EncryptedPayload []byte    `bun:"encrypted_payload,notnull"`
	CreatedAt        time.Time `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt        time.Time `bun:"updated_at,notnull,default:current_timestamp"`
}

// ImportSource configures a periodic gallery-dl import subscription.
type ImportSource struct {
	bun.BaseModel `bun:"table:import_sources,alias:isrc"`

	ID              uuid.UUID       `bun:",pk,type:uuid"`
	Name            string          `bun:",notnull"`
	Site            string          `bun:",notnull"`
	URL             string          `bun:",notnull"`
	Enabled         bool            `bun:",notnull,default:true"`
	IntervalMinutes int             `bun:"interval_minutes,notnull,default:60"`
	AbortAfterSkips int             `bun:"abort_after_skips,notnull,default:5"`
	MaxItemsPerRun  int             `bun:"max_items_per_run,notnull,default:100"`
	SleepMinSec     *float64        `bun:"sleep_min_sec"`
	SleepMaxSec     *float64        `bun:"sleep_max_sec"`
	SleepRequestMin *float64        `bun:"sleep_request_min"`
	SleepRequestMax *float64        `bun:"sleep_request_max"`
	CookieProfile   *string         `bun:"cookie_profile"`
	EnableRealCls   *bool           `bun:"enable_real_cls"`
	ExtraOptions    json.RawMessage `bun:"extra_options,notnull,type:jsonb"`
	LastRunAt       *time.Time      `bun:"last_run_at"`
	LastStatus      *string         `bun:"last_status"`
	LastError       *string         `bun:"last_error"`
	CreatedAt       time.Time       `bun:",notnull,default:current_timestamp"`
	UpdatedAt       time.Time       `bun:",notnull,default:current_timestamp"`
}

// ImportRun tracks one execution of a manual URL import or periodic import source.
type ImportRun struct {
	bun.BaseModel `bun:"table:import_runs,alias:irun"`

	ID               uuid.UUID  `bun:",pk,type:uuid"`
	SourceID         *uuid.UUID `bun:"source_id,type:uuid"`
	ResumedFromRunID *uuid.UUID `bun:"resumed_from_run_id,type:uuid"`
	Trigger          string     `bun:"trigger,notnull"`
	TargetURL        string     `bun:"target_url,notnull"`
	SiteHint         *string    `bun:"site_hint"`
	CookieProfile    *string    `bun:"cookie_profile"`
	MaxItems         int        `bun:"max_items,notnull,default:0"`
	EnableRealCls    *bool      `bun:"enable_real_cls"`
	Status           string     `bun:"status,notnull"`
	RiverJobID       *int64     `bun:"river_job_id"`
	DiscoveredCount  int        `bun:"discovered_count,notnull,default:0"`
	ImportedCount    int        `bun:"imported_count,notnull,default:0"`
	SkippedCount     int        `bun:"skipped_count,notnull,default:0"`
	FailedCount      int        `bun:"failed_count,notnull,default:0"`
	AbortedEarly     bool       `bun:"aborted_early,notnull,default:false"`
	ResumeCursor     *string    `bun:"resume_cursor"`
	ErrorMessage     *string    `bun:"error_message"`
	StartedAt        *time.Time `bun:"started_at"`
	FinishedAt       *time.Time `bun:"finished_at"`
	CreatedAt        time.Time  `bun:",notnull,default:current_timestamp"`
}

// ImageVariant represents a generated image derivative (e.g. thumbnail or preview).
type ImageVariant struct {
	bun.BaseModel `bun:"table:image_variants,alias:iv"`

	ID          uuid.UUID `bun:",pk,type:uuid"`
	ImageID     uuid.UUID `bun:",notnull,type:uuid"`
	Kind        string    `bun:",notnull"`
	SpecVersion int       `bun:"spec_version,notnull,default:1"`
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

// ImageTag represents an active per-image tag assignment.
type ImageTag struct {
	bun.BaseModel `bun:"table:image_tags,alias:it"`

	ImageID    uuid.UUID `bun:",pk,type:uuid"`
	TagID      int64     `bun:",pk"`
	Source     string    `bun:",notnull"`
	Confidence *float32  `bun:","`
	CreatedAt  time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt  time.Time `bun:",notnull,default:current_timestamp"`
}

// ImageTagSuppression records a manually removed tag so automated taggers/classifiers do not re-add it.
type ImageTagSuppression struct {
	bun.BaseModel `bun:"table:image_tag_suppressions,alias:its"`

	ImageID   uuid.UUID `bun:"image_id,pk,type:uuid"`
	TagID     int64     `bun:"tag_id,pk"`
	CreatedAt time.Time `bun:"created_at,notnull,default:current_timestamp"`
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

// SavedSearch stores a user-defined library search preset and its display order.
type SavedSearch struct {
	bun.BaseModel `bun:"table:saved_searches,alias:ss"`

	ID            uuid.UUID `bun:",pk,type:uuid"`
	Name          string    `bun:",notnull"`
	Tags          []string  `bun:",array,notnull,default:'{}'"`
	ExcludeTags   []string  `bun:"exclude_tags,array,notnull,default:'{}'"`
	Query         string    `bun:",notnull,default:''"`
	Tagged        string    `bun:",notnull,default:'all'"`
	FavoritesOnly bool      `bun:"favorites_only,notnull,default:false"`
	GroupBy       string    `bun:"group_by,notnull,default:'none'"`
	Sort          string    `bun:",notnull,default:'newest'"`
	Position      int       `bun:",notnull,default:0"`
	CreatedAt     time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt     time.Time `bun:",notnull,default:current_timestamp"`
}

// RestoredImageRecord pairs a restored image ID with its prior deleted_reason.
type RestoredImageRecord struct {
	ID             uuid.UUID `bun:"id"`
	PreviousReason string    `bun:"reason"`
}

// SavedSearchSampleImage summarizes a preview image matching a saved search.
type SavedSearchSampleImage struct {
	ID        uuid.UUID
	ThumbHash *string
	Rating    *string
}

// SavedSearchPreview holds the total matching count and preview thumbnails for a saved search.
type SavedSearchPreview struct {
	MatchCount   int64
	SampleImages []SavedSearchSampleImage
}

// BatchTagAddInput describes one tag to attach during a batch manual tag edit.
type BatchTagAddInput struct {
	Name     string
	Category string
}
