package settings

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/yasamari/tan/backend/internal/events"
)

const (
	KeyTagger      = "tagger"
	KeyUpload      = "upload"
	KeyVectorIndex = "vector_index"
	KeyTagIndex    = "tag_index"
	NotifyChannel  = events.ChannelAppSettingsChanged

	DefaultTaggerModelID               = "yasamari/pixai-tagger-v1.0-onnx"
	DefaultTaggerModelRevision         = "main"
	DefaultTaggerModelFile             = "model.onnx"
	DefaultMaxUploadBytes              = int64(50 * 1024 * 1024)
	DefaultVectorIndexEnabled          = true
	DefaultVectorIndexIntervalMinutes  = 6 * 60
	DefaultTagIndexEnabled             = true
	DefaultTagIndexSyncIntervalMinutes = 24 * 60
	DefaultTagIndexBundleURL           = "https://di.jannchie.com/index_bundle.bin"
	DefaultTagIndexJaSupplementURL     = "https://raw.githubusercontent.com/Jannchie/pictoria/main/server/data/tag.ja.json"
)

// ErrValidation is returned when settings fail validation.
var ErrValidation = errors.New("invalid settings")

// ValidationError carries a field location and message for structured API error responses.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

// TaggerThresholds holds optional per-category probability thresholds.
// A nil value defers to the model's built-in default threshold.
type TaggerThresholds struct {
	General   *float64 `json:"general"`
	Character *float64 `json:"character"`
	Copyright *float64 `json:"copyright"`
	Style     *float64 `json:"style"`
	Meta      *float64 `json:"meta"`
	Rating    *float64 `json:"rating"`
}

// TaggerSettings holds the globally shared tagger model and threshold settings.
type TaggerSettings struct {
	ModelID       string           `json:"model_id"`
	ModelRevision string           `json:"model_revision"`
	ModelFile     string           `json:"model_file"`
	Thresholds    TaggerThresholds `json:"thresholds"`
}

// UploadSettings holds the globally shared upload settings.
type UploadSettings struct {
	MaxUploadBytes int64 `json:"max_upload_bytes"`
}

// VectorIndexSettings holds the globally shared VectorChord maintenance schedule settings.
type VectorIndexSettings struct {
	Enabled                    bool `json:"enabled"`
	MaintenanceIntervalMinutes int  `json:"maintenance_interval_minutes"`
}

// TagIndexSettings holds the globally shared danbooru-tag-index sync schedule and source URLs.
type TagIndexSettings struct {
	Enabled             bool   `json:"enabled"`
	SyncIntervalMinutes int    `json:"sync_interval_minutes"`
	BundleURL           string `json:"bundle_url"`
	JaSupplementURL     string `json:"ja_supplement_url"`
}

// Snapshot is an immutable point-in-time view of all effective global settings.
type Snapshot struct {
	Tagger          TaggerSettings
	TaggerIsDefault bool
	TaggerUpdatedAt *time.Time

	Upload          UploadSettings
	UploadIsDefault bool
	UploadUpdatedAt *time.Time

	VectorIndex          VectorIndexSettings
	VectorIndexIsDefault bool
	VectorIndexUpdatedAt *time.Time

	TagIndex          TagIndexSettings
	TagIndexIsDefault bool
	TagIndexUpdatedAt *time.Time
}

// DefaultTaggerSettings returns the built-in default tagger settings.
func DefaultTaggerSettings() TaggerSettings {
	return TaggerSettings{
		ModelID:       DefaultTaggerModelID,
		ModelRevision: DefaultTaggerModelRevision,
		ModelFile:     DefaultTaggerModelFile,
	}
}

// DefaultUploadSettings returns the built-in default upload settings.
func DefaultUploadSettings() UploadSettings {
	return UploadSettings{
		MaxUploadBytes: DefaultMaxUploadBytes,
	}
}

// DefaultVectorIndexSettings returns the built-in default vector index maintenance settings.
func DefaultVectorIndexSettings() VectorIndexSettings {
	return VectorIndexSettings{
		Enabled:                    DefaultVectorIndexEnabled,
		MaintenanceIntervalMinutes: DefaultVectorIndexIntervalMinutes,
	}
}

// DefaultTagIndexSettings returns the built-in default tag index sync settings.
func DefaultTagIndexSettings() TagIndexSettings {
	return TagIndexSettings{
		Enabled:             DefaultTagIndexEnabled,
		SyncIntervalMinutes: DefaultTagIndexSyncIntervalMinutes,
		BundleURL:           DefaultTagIndexBundleURL,
		JaSupplementURL:     DefaultTagIndexJaSupplementURL,
	}
}

// DefaultSnapshot returns a Snapshot populated with built-in defaults.
func DefaultSnapshot() Snapshot {
	return Snapshot{
		Tagger:               DefaultTaggerSettings(),
		TaggerIsDefault:      true,
		Upload:               DefaultUploadSettings(),
		UploadIsDefault:      true,
		VectorIndex:          DefaultVectorIndexSettings(),
		VectorIndexIsDefault: true,
		TagIndex:             DefaultTagIndexSettings(),
		TagIndexIsDefault:    true,
	}
}

// Normalize trims whitespace and applies defaults for optional blank fields.
func (s TaggerSettings) Normalize() TaggerSettings {
	s.ModelID = strings.TrimSpace(s.ModelID)
	s.ModelRevision = strings.TrimSpace(s.ModelRevision)
	if s.ModelRevision == "" {
		s.ModelRevision = DefaultTaggerModelRevision
	}
	s.ModelFile = strings.TrimSpace(s.ModelFile)
	if s.ModelFile == "" {
		s.ModelFile = DefaultTaggerModelFile
	}
	s.Thresholds = TaggerThresholds{
		General:   cloneFloatPtr(s.Thresholds.General),
		Character: cloneFloatPtr(s.Thresholds.Character),
		Copyright: cloneFloatPtr(s.Thresholds.Copyright),
		Style:     cloneFloatPtr(s.Thresholds.Style),
		Meta:      cloneFloatPtr(s.Thresholds.Meta),
		Rating:    cloneFloatPtr(s.Thresholds.Rating),
	}
	return s
}

// Validate checks invariants on TaggerSettings.
func (s TaggerSettings) Validate() error {
	if s.ModelID == "" {
		return &ValidationError{Field: "model_id", Message: "must not be empty"}
	}
	if strings.ContainsAny(s.ModelID, "\r\n\t ") {
		return &ValidationError{Field: "model_id", Message: "must not contain whitespace"}
	}
	if s.ModelRevision == "" {
		return &ValidationError{Field: "model_revision", Message: "must not be empty"}
	}
	if strings.ContainsAny(s.ModelRevision, "\r\n\t ") {
		return &ValidationError{Field: "model_revision", Message: "must not contain whitespace"}
	}
	if s.ModelFile == "" {
		return &ValidationError{Field: "model_file", Message: "must not be empty"}
	}
	if strings.Contains(s.ModelFile, "..") || strings.HasPrefix(s.ModelFile, "/") || strings.ContainsAny(s.ModelFile, "\\\r\n\t") {
		return &ValidationError{Field: "model_file", Message: "must be a valid relative filename"}
	}
	for _, item := range []struct {
		field string
		val   *float64
	}{
		{"thresholds.general", s.Thresholds.General},
		{"thresholds.character", s.Thresholds.Character},
		{"thresholds.copyright", s.Thresholds.Copyright},
		{"thresholds.style", s.Thresholds.Style},
		{"thresholds.meta", s.Thresholds.Meta},
		{"thresholds.rating", s.Thresholds.Rating},
	} {
		if item.val != nil {
			if err := ValidateThreshold(*item.val); err != nil {
				return &ValidationError{Field: item.field, Message: err.Error()}
			}
		}
	}
	return nil
}

// Equal reports whether two TaggerSettings values are identical.
func (s TaggerSettings) Equal(other TaggerSettings) bool {
	return s.ModelID == other.ModelID &&
		s.ModelRevision == other.ModelRevision &&
		s.ModelFile == other.ModelFile &&
		floatPtrEqual(s.Thresholds.General, other.Thresholds.General) &&
		floatPtrEqual(s.Thresholds.Character, other.Thresholds.Character) &&
		floatPtrEqual(s.Thresholds.Copyright, other.Thresholds.Copyright) &&
		floatPtrEqual(s.Thresholds.Style, other.Thresholds.Style) &&
		floatPtrEqual(s.Thresholds.Meta, other.Thresholds.Meta) &&
		floatPtrEqual(s.Thresholds.Rating, other.Thresholds.Rating)
}

// ModelEqual reports whether model identity fields match (ignoring thresholds).
func (s TaggerSettings) ModelEqual(other TaggerSettings) bool {
	return s.ModelID == other.ModelID &&
		s.ModelRevision == other.ModelRevision &&
		s.ModelFile == other.ModelFile
}

// Validate checks invariants on UploadSettings.
func (s UploadSettings) Validate() error {
	if s.MaxUploadBytes <= 0 {
		return &ValidationError{Field: "max_upload_bytes", Message: "must be positive"}
	}
	return nil
}

// Normalize fills default interval when unset.
func (s VectorIndexSettings) Normalize() VectorIndexSettings {
	if s.MaintenanceIntervalMinutes <= 0 {
		s.MaintenanceIntervalMinutes = DefaultVectorIndexIntervalMinutes
	}
	return s
}

// Validate checks invariants on VectorIndexSettings.
func (s VectorIndexSettings) Validate() error {
	if s.MaintenanceIntervalMinutes < 1 {
		return &ValidationError{Field: "maintenance_interval_minutes", Message: "must be at least 1 minute"}
	}
	return nil
}

// ParsedInterval returns the validated maintenance interval duration.
func (s VectorIndexSettings) ParsedInterval() time.Duration {
	if s.MaintenanceIntervalMinutes < 1 {
		return time.Duration(DefaultVectorIndexIntervalMinutes) * time.Minute
	}
	return time.Duration(s.MaintenanceIntervalMinutes) * time.Minute
}

// Normalize trims whitespace and fills default interval/URLs when blank.
func (s TagIndexSettings) Normalize() TagIndexSettings {
	if s.SyncIntervalMinutes <= 0 {
		s.SyncIntervalMinutes = DefaultTagIndexSyncIntervalMinutes
	}
	s.BundleURL = strings.TrimSpace(s.BundleURL)
	if s.BundleURL == "" {
		s.BundleURL = DefaultTagIndexBundleURL
	}
	s.JaSupplementURL = strings.TrimSpace(s.JaSupplementURL)
	return s
}

// Validate checks invariants on TagIndexSettings.
func (s TagIndexSettings) Validate() error {
	if s.SyncIntervalMinutes < 1 {
		return &ValidationError{Field: "sync_interval_minutes", Message: "must be at least 1 minute"}
	}
	if err := validateHTTPURL(s.BundleURL); err != nil {
		return &ValidationError{Field: "bundle_url", Message: err.Error()}
	}
	if s.JaSupplementURL != "" {
		if err := validateHTTPURL(s.JaSupplementURL); err != nil {
			return &ValidationError{Field: "ja_supplement_url", Message: err.Error()}
		}
	}
	return nil
}

// ParsedInterval returns the validated sync interval duration.
func (s TagIndexSettings) ParsedInterval() time.Duration {
	if s.SyncIntervalMinutes < 1 {
		return time.Duration(DefaultTagIndexSyncIntervalMinutes) * time.Minute
	}
	return time.Duration(s.SyncIntervalMinutes) * time.Minute
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be a valid http or https URL")
	}
	return nil
}

// ValidateThreshold reports whether v is a finite probability strictly between 0 and 1.
func ValidateThreshold(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v >= 1 {
		return errors.New("must be in (0, 1)")
	}
	return nil
}

func cloneFloatPtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func floatPtrEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// Clone returns a deep copy of Snapshot.
func (s Snapshot) Clone() Snapshot {
	return Snapshot{
		Tagger:               s.Tagger.Normalize(),
		TaggerIsDefault:      s.TaggerIsDefault,
		TaggerUpdatedAt:      cloneTimePtr(s.TaggerUpdatedAt),
		Upload:               s.Upload,
		UploadIsDefault:      s.UploadIsDefault,
		UploadUpdatedAt:      cloneTimePtr(s.UploadUpdatedAt),
		VectorIndex:          s.VectorIndex.Normalize(),
		VectorIndexIsDefault: s.VectorIndexIsDefault,
		VectorIndexUpdatedAt: cloneTimePtr(s.VectorIndexUpdatedAt),
		TagIndex:             s.TagIndex.Normalize(),
		TagIndexIsDefault:    s.TagIndexIsDefault,
		TagIndexUpdatedAt:    cloneTimePtr(s.TagIndexUpdatedAt),
	}
}
