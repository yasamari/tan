package api

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/importer"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/settings"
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

// ImageService defines upload, lookup, deletion, trash management, favorite, and batch archive/lifecycle operations required by the HTTP API.
type ImageService interface {
	Upload(ctx context.Context, params media.UploadParams) (*media.Image, error)
	GetArtworkDetail(ctx context.Context, imageID uuid.UUID) (*media.ArtworkDetail, error)
	OpenImageFile(ctx context.Context, imageID uuid.UUID, variantKind string) (*media.OpenedImageFile, error)
	DeleteImage(ctx context.Context, imageID uuid.UUID) error
	RestoreImage(ctx context.Context, imageID uuid.UUID) error
	PermanentlyDeleteImage(ctx context.Context, imageID uuid.UUID) error
	EmptyTrash(ctx context.Context) (int64, error)
	SetFavorite(ctx context.Context, imageID uuid.UUID, favorite bool) (*time.Time, error)
	BatchSetFavorite(ctx context.Context, imageIDs []uuid.UUID, favorite bool) (int64, error)
	BatchTrashImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error)
	BatchRestoreImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error)
	BatchPermanentlyDeleteImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error)
	BatchRetagImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error)
	PrepareImagesArchive(ctx context.Context, imageIDs []uuid.UUID) ([]media.ArchiveEntry, error)
	WriteImagesZip(ctx context.Context, w io.Writer, entries []media.ArchiveEntry) error
}

// LibraryService defines artwork/image listing, trash listing, saved searches, and similarity operations required by the HTTP API.
type LibraryService interface {
	ListArtworks(ctx context.Context, params media.ListImagesParams) (*media.ArtworkPage, string, error)
	ListImages(ctx context.Context, params media.ListImagesParams) (*media.LibraryPage, string, error)
	ListTrashedImages(ctx context.Context, reason, cursor string, limit int) (*media.TrashPage, string, error)
	ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int, safeMode bool) (*media.SimilarImagesResult, error)
	ListSavedSearches(ctx context.Context, includePreview, safeMode bool) (*media.SavedSearchListResult, error)
	CreateSavedSearch(ctx context.Context, in media.SavedSearchInput) (*media.SavedSearch, error)
	UpdateSavedSearch(ctx context.Context, id uuid.UUID, in media.SavedSearchInput) (*media.SavedSearch, error)
	DeleteSavedSearch(ctx context.Context, id uuid.UUID) error
	ReorderSavedSearches(ctx context.Context, orderedIDs []uuid.UUID) ([]media.SavedSearch, error)
}

// TagService defines tag listing, category update, and single/batch per-image tag operations required by the HTTP API.
type TagService interface {
	ListTags(ctx context.Context, filter media.TagListFilter) (*media.TagListResult, error)
	UpdateTagCategory(ctx context.Context, tagID int64, category string) (*media.Tag, error)
	AddImageTag(ctx context.Context, imageID uuid.UUID, name, category string) ([]media.ImageTag, error)
	RemoveImageTag(ctx context.Context, imageID uuid.UUID, tagID int64) ([]media.ImageTag, error)
	BatchUpdateImageTags(ctx context.Context, imageIDs []uuid.UUID, addTags []media.BatchAddTag, removeTags []string) (int64, error)
}

// SettingsService defines globally shared runtime settings operations required by the HTTP API.
type SettingsService interface {
	Snapshot() settings.Snapshot
	MaxUploadBytes() int64
	UpdateTagger(ctx context.Context, next settings.TaggerSettings) (settings.Snapshot, error)
	ResetTagger(ctx context.Context) (settings.Snapshot, error)
	UpdateUpload(ctx context.Context, next settings.UploadSettings) (settings.Snapshot, error)
	ResetUpload(ctx context.Context) (settings.Snapshot, error)
	UpdateVectorIndex(ctx context.Context, next settings.VectorIndexSettings) (settings.Snapshot, error)
	ResetVectorIndex(ctx context.Context) (settings.Snapshot, error)
	UpdateTagIndex(ctx context.Context, next settings.TagIndexSettings) (settings.Snapshot, error)
	ResetTagIndex(ctx context.Context) (settings.Snapshot, error)
	UpdateValidation(ctx context.Context, next settings.ValidationSettings) (settings.Snapshot, error)
	ResetValidation(ctx context.Context) (settings.Snapshot, error)
	UpdateImporter(ctx context.Context, next settings.ImporterSettings) (settings.Snapshot, error)
	ResetImporter(ctx context.Context) (settings.Snapshot, error)
	UpdateTrash(ctx context.Context, next settings.TrashSettings) (settings.Snapshot, error)
	ResetTrash(ctx context.Context) (settings.Snapshot, error)
}

// ImportService manages gallery-dl URL imports, periodic sources, run history, and encrypted site credentials.
type ImportService interface {
	CookieProfiles(ctx context.Context) []string
	ConfiguredTokens(ctx context.Context) []string
	ListCredentials(ctx context.Context) ([]importer.CredentialSummary, error)
	UpsertCredential(ctx context.Context, in importer.CredentialInput) (*importer.CredentialSummary, error)
	DeleteCredential(ctx context.Context, id uuid.UUID) error
	ListSources(ctx context.Context) ([]db.ImportSource, error)
	CreateSource(ctx context.Context, in importer.SourceInput) (*db.ImportSource, error)
	UpdateSource(ctx context.Context, id uuid.UUID, in importer.SourceInput) (*db.ImportSource, error)
	DeleteSource(ctx context.Context, id uuid.UUID) error
	RunSourceNow(ctx context.Context, id uuid.UUID, abortAfterSkips *int, maxItems *int) (*db.ImportRun, error)
	SubmitURL(ctx context.Context, in importer.SubmitURLInput) (*db.ImportRun, error)
	ListRuns(ctx context.Context, sourceID *uuid.UUID, limit int) ([]db.ImportRun, error)
	GetRunLog(ctx context.Context, id uuid.UUID, offset *int64, limit int) (*importer.RunLogResult, error)
	CancelRun(ctx context.Context, id uuid.UUID) (*db.ImportRun, error)
	ResumeRun(ctx context.Context, id uuid.UUID, maxItems *int) (*db.ImportRun, error)
}

// EmbeddingStatsProvider reports embedding model consistency statistics.
type EmbeddingStatsProvider interface {
	GetEmbeddingModelStats(ctx context.Context, currentModelID string) (*db.EmbeddingModelStats, error)
}

var (
	_ AuthService            = (*auth.Service)(nil)
	_ ImageService           = (*media.ImageService)(nil)
	_ LibraryService         = (*media.LibraryService)(nil)
	_ TagService             = (*media.TagService)(nil)
	_ Pinger                 = (*db.Handle)(nil)
	_ SettingsService        = (*settings.Service)(nil)
	_ ImportService          = (*importer.Service)(nil)
	_ EmbeddingStatsProvider = (*db.BunTagRepository)(nil)
)

// RouterDeps bundles the dependencies required to construct the HTTP router.
type RouterDeps struct {
	AuthService     AuthService
	Pinger          Pinger
	ImageService    ImageService
	LibraryService  LibraryService
	TagService      TagService
	AdminJobService jobs.AdminJobService
	SettingsService SettingsService
	ImportService   ImportService
	EmbeddingStats  EmbeddingStatsProvider
	EventHub        *events.Hub
	AuthRateLimiter *RateLimiter
	Logger          *slog.Logger
}
