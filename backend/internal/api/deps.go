package api

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
)

// Pinger checks backend dependencies (such as PostgreSQL) for readiness.
type Pinger interface {
	Ping(ctx context.Context) error
}

// AuthService defines the single-password authentication operations required by the HTTP API.
type AuthService interface {
	Login(ctx context.Context, params auth.LoginParams) (*auth.AuthResult, error)
	Authenticate(ctx context.Context, rawToken string) (*auth.AuthenticatedSession, error)
}

// ImageService defines upload, lookup, deletion, and per-image tag operations required by the HTTP API.
type ImageService interface {
	Upload(ctx context.Context, params media.UploadParams) (*media.Image, error)
	GetImageDetail(ctx context.Context, imageID uuid.UUID) (*media.ImageDetail, error)
	OpenImageFile(ctx context.Context, imageID uuid.UUID, variantKind string) (*media.OpenedImageFile, error)
	DeleteImage(ctx context.Context, imageID uuid.UUID) error
}

// LibraryService defines library listing and similarity operations required by the HTTP API.
type LibraryService interface {
	ListImages(ctx context.Context, params media.ListImagesParams) (*media.LibraryPage, string, error)
	ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) (*media.SimilarImagesResult, error)
}

// TagService defines tag listing and category update operations required by the HTTP API.
type TagService interface {
	ListTags(ctx context.Context, filter media.TagListFilter) (*media.TagListResult, error)
	UpdateTagCategory(ctx context.Context, tagID int64, category string) (*media.Tag, error)
	AddImageTag(ctx context.Context, imageID uuid.UUID, name, category string) ([]media.ImageTag, error)
	RemoveImageTag(ctx context.Context, imageID uuid.UUID, tagID int64) ([]media.ImageTag, error)
}

var (
	_ AuthService    = (*auth.Service)(nil)
	_ ImageService   = (*media.ImageService)(nil)
	_ LibraryService = (*media.LibraryService)(nil)
	_ TagService     = (*media.TagService)(nil)
	_ Pinger         = (*db.Handle)(nil)
)

// RouterDeps bundles the dependencies required to construct the HTTP router.
type RouterDeps struct {
	AuthService     AuthService
	Pinger          Pinger
	ImageService    ImageService
	LibraryService  LibraryService
	TagService      TagService
	AdminJobService jobs.AdminJobService
	AuthRateLimiter *RateLimiter
	Logger          *slog.Logger
}
