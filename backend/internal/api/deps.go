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

// AuthService defines the authentication and session operations required by the HTTP API.
type AuthService interface {
	GetConfig(ctx context.Context) (auth.AuthConfig, error)
	Register(ctx context.Context, params auth.RegisterParams) (*auth.AuthResult, error)
	Login(ctx context.Context, params auth.LoginParams) (*auth.AuthResult, error)
	Authenticate(ctx context.Context, rawToken string) (*auth.AuthenticatedSession, error)
	Logout(ctx context.Context, userID, sessionID uuid.UUID) error
	ChangePassword(ctx context.Context, params auth.ChangePasswordParams) (*auth.ChangePasswordResult, error)
	ListSessions(ctx context.Context, userID, currentSessionID uuid.UUID) ([]auth.SessionInfo, error)
	RevokeSession(ctx context.Context, userID, targetSessionID uuid.UUID) error
	RevokeOtherSessions(ctx context.Context, userID, currentSessionID uuid.UUID) (int64, error)
}

// MediaService defines the image, library, and tag operations required by the HTTP API.
type MediaService interface {
	Upload(ctx context.Context, params media.UploadParams) (*db.Image, error)
	ListImages(ctx context.Context, params media.ListImagesParams) (*db.LibraryPage, string, error)
	GetImageDetail(ctx context.Context, imageID, viewerID uuid.UUID, viewerRole string) (*media.ImageDetail, error)
	OpenImageFile(ctx context.Context, imageID uuid.UUID, variantKind string) (*media.OpenedImageFile, error)
	DeleteImage(ctx context.Context, imageID, actorID uuid.UUID, actorRole string) error
	ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) ([]db.SimilarImageItem, bool, error)
	AddImageTag(ctx context.Context, imageID uuid.UUID, name, category string) ([]db.ImageTagWithDetails, error)
	RemoveImageTag(ctx context.Context, imageID uuid.UUID, tagID int64) ([]db.ImageTagWithDetails, error)
	ListTags(ctx context.Context, filter db.TagListFilter) (*db.TagListResult, error)
	UpdateTagCategory(ctx context.Context, tagID int64, category string) (*db.Tag, error)
}

var (
	_ AuthService  = (*auth.Service)(nil)
	_ MediaService = (*media.Service)(nil)
	_ Pinger       = (*db.Handle)(nil)
)

// RouterDeps bundles the dependencies required to construct the HTTP router.
type RouterDeps struct {
	AuthService     AuthService
	Pinger          Pinger
	MediaService    MediaService
	AdminJobService jobs.AdminService
	AuthRateLimiter *RateLimiter
	Logger          *slog.Logger
}
