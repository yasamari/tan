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
	KeyValidation  = "validation"
	KeyImporter    = "importer"
	KeyTrash       = "trash"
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

	DefaultRealClsEnabled              = true
	DefaultRealClsModelID              = "deepghs/anime_real_cls"
	DefaultRealClsModelRevision        = "main"
	DefaultRealClsModelVariant         = "mobilenetv3_v1.4_dist"
	DefaultRealClsThreshold            = 0.5
	DefaultRealClsRunOnManualUpload    = true

	DefaultClassificationEnabled       = true
	DefaultClassificationModelID       = "deepghs/anime_classification"
	DefaultClassificationModelRevision = "main"
	DefaultClassificationModelVariant  = "mobilenetv3_v1.5_dist"
	DefaultNotPaintingThreshold        = 0.5
	DefaultClassificationTagCategory   = "meta"
	DefaultClassificationTagPrefix     = "cls:"

	DefaultImporterEnabled             = true
	DefaultImporterMaxItemsPerRun      = 0
	DefaultImporterAbortAfterSkips     = 5
	DefaultImporterSleepMinSec         = 1.0
	DefaultImporterSleepMaxSec         = 3.0
	DefaultImporterSleepRequestMinSec  = 2.0
	DefaultImporterSleepRequestMaxSec  = 5.0
	DefaultImporterRunTimeoutMinutes   = 0

	TrashPurgeScopeAuto = "auto"
	TrashPurgeScopeAll  = "all"

	DefaultTrashAutoPurgeEnabled = true
	DefaultTrashRetentionDays    = 30
	DefaultTrashPurgeScope       = TrashPurgeScopeAuto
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

// RealClsSettings configures the deepghs/anime_real_cls pre-stage classifier.
type RealClsSettings struct {
	Enabled           bool    `json:"enabled"`
	ModelID           string  `json:"model_id"`
	ModelRevision     string  `json:"model_revision"`
	ModelVariant      string  `json:"model_variant"`
	RealThreshold     float64 `json:"real_threshold"`
	RunOnManualUpload bool    `json:"run_on_manual_upload"`
}

// ClassificationSettings configures the deepghs/anime_classification pre-stage classifier.
type ClassificationSettings struct {
	Enabled              bool    `json:"enabled"`
	ModelID              string  `json:"model_id"`
	ModelRevision        string  `json:"model_revision"`
	ModelVariant         string  `json:"model_variant"`
	NotPaintingThreshold float64 `json:"not_painting_threshold"`
	TagCategory          string  `json:"tag_category"`
	TagPrefix            string  `json:"tag_prefix"`
}

// ValidationSettings bundles pre-stage validation and anime classification settings.
type ValidationSettings struct {
	RealCls        RealClsSettings        `json:"real_cls"`
	Classification ClassificationSettings `json:"classification"`
}

// SiteImportConfig holds per-site gallery-dl defaults.
type SiteImportConfig struct {
	DefaultCookieProfile string   `json:"default_cookie_profile,omitempty"`
	SleepMinSec          *float64 `json:"sleep_min_sec,omitempty"`
	SleepMaxSec          *float64 `json:"sleep_max_sec,omitempty"`
	SleepRequestMinSec   *float64 `json:"sleep_request_min_sec,omitempty"`
	SleepRequestMaxSec   *float64 `json:"sleep_request_max_sec,omitempty"`
}

// ImporterSettings configures global gallery-dl URL import and rate-limiting defaults.
type ImporterSettings struct {
	Enabled                   bool                        `json:"enabled"`
	DefaultMaxItemsPerRun     int                         `json:"default_max_items_per_run"`
	DefaultAbortAfterSkips    int                         `json:"default_abort_after_skips"`
	DefaultSleepMinSec        float64                     `json:"default_sleep_min_sec"`
	DefaultSleepMaxSec        float64                     `json:"default_sleep_max_sec"`
	DefaultSleepRequestMinSec float64                     `json:"default_sleep_request_min_sec"`
	DefaultSleepRequestMaxSec float64                     `json:"default_sleep_request_max_sec"`
	RunTimeoutMinutes         int                         `json:"run_timeout_minutes"`
	SiteConfigs               map[string]SiteImportConfig `json:"site_configs"`
}

// TrashSettings configures periodic automatic purging of expired trashed images.
type TrashSettings struct {
	AutoPurgeEnabled bool   `json:"auto_purge_enabled"`
	RetentionDays    int    `json:"retention_days"`
	Scope            string `json:"scope"`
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

	Validation          ValidationSettings
	ValidationIsDefault bool
	ValidationUpdatedAt *time.Time

	Importer          ImporterSettings
	ImporterIsDefault bool
	ImporterUpdatedAt *time.Time

	Trash          TrashSettings
	TrashIsDefault bool
	TrashUpdatedAt *time.Time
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

// DefaultValidationSettings returns the built-in default pre-stage validation and classification settings.
func DefaultValidationSettings() ValidationSettings {
	return ValidationSettings{
		RealCls: RealClsSettings{
			Enabled:           DefaultRealClsEnabled,
			ModelID:           DefaultRealClsModelID,
			ModelRevision:     DefaultRealClsModelRevision,
			ModelVariant:      DefaultRealClsModelVariant,
			RealThreshold:     DefaultRealClsThreshold,
			RunOnManualUpload: DefaultRealClsRunOnManualUpload,
		},
		Classification: ClassificationSettings{
			Enabled:              DefaultClassificationEnabled,
			ModelID:              DefaultClassificationModelID,
			ModelRevision:        DefaultClassificationModelRevision,
			ModelVariant:         DefaultClassificationModelVariant,
			NotPaintingThreshold: DefaultNotPaintingThreshold,
			TagCategory:          DefaultClassificationTagCategory,
			TagPrefix:            DefaultClassificationTagPrefix,
		},
	}
}

// DefaultImporterSettings returns the built-in default gallery-dl import settings.
func DefaultImporterSettings() ImporterSettings {
	return ImporterSettings{
		Enabled:                   DefaultImporterEnabled,
		DefaultMaxItemsPerRun:     DefaultImporterMaxItemsPerRun,
		DefaultAbortAfterSkips:    DefaultImporterAbortAfterSkips,
		DefaultSleepMinSec:        DefaultImporterSleepMinSec,
		DefaultSleepMaxSec:        DefaultImporterSleepMaxSec,
		DefaultSleepRequestMinSec: DefaultImporterSleepRequestMinSec,
		DefaultSleepRequestMaxSec: DefaultImporterSleepRequestMaxSec,
		RunTimeoutMinutes:         DefaultImporterRunTimeoutMinutes,
		SiteConfigs:               map[string]SiteImportConfig{},
	}
}

// DefaultTrashSettings returns the built-in default trash auto-purge settings.
func DefaultTrashSettings() TrashSettings {
	return TrashSettings{
		AutoPurgeEnabled: DefaultTrashAutoPurgeEnabled,
		RetentionDays:    DefaultTrashRetentionDays,
		Scope:            DefaultTrashPurgeScope,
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
		Validation:           DefaultValidationSettings(),
		ValidationIsDefault:  true,
		Importer:             DefaultImporterSettings(),
		ImporterIsDefault:    true,
		Trash:                DefaultTrashSettings(),
		TrashIsDefault:       true,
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

// Normalize trims fields and fills defaults for ValidationSettings.
func (s ValidationSettings) Normalize() ValidationSettings {
	s.RealCls.ModelID = strings.TrimSpace(s.RealCls.ModelID)
	if s.RealCls.ModelID == "" {
		s.RealCls.ModelID = DefaultRealClsModelID
	}
	s.RealCls.ModelRevision = strings.TrimSpace(s.RealCls.ModelRevision)
	if s.RealCls.ModelRevision == "" {
		s.RealCls.ModelRevision = DefaultRealClsModelRevision
	}
	s.RealCls.ModelVariant = strings.TrimSpace(s.RealCls.ModelVariant)
	if s.RealCls.ModelVariant == "" {
		s.RealCls.ModelVariant = DefaultRealClsModelVariant
	}
	if s.RealCls.RealThreshold == 0 {
		s.RealCls.RealThreshold = DefaultRealClsThreshold
	}

	s.Classification.ModelID = strings.TrimSpace(s.Classification.ModelID)
	if s.Classification.ModelID == "" {
		s.Classification.ModelID = DefaultClassificationModelID
	}
	s.Classification.ModelRevision = strings.TrimSpace(s.Classification.ModelRevision)
	if s.Classification.ModelRevision == "" {
		s.Classification.ModelRevision = DefaultClassificationModelRevision
	}
	s.Classification.ModelVariant = strings.TrimSpace(s.Classification.ModelVariant)
	if s.Classification.ModelVariant == "" {
		s.Classification.ModelVariant = DefaultClassificationModelVariant
	}
	if s.Classification.NotPaintingThreshold == 0 {
		s.Classification.NotPaintingThreshold = DefaultNotPaintingThreshold
	}
	s.Classification.TagCategory = strings.ToLower(strings.TrimSpace(s.Classification.TagCategory))
	if s.Classification.TagCategory == "" {
		s.Classification.TagCategory = DefaultClassificationTagCategory
	}
	s.Classification.TagPrefix = strings.ToLower(strings.TrimSpace(s.Classification.TagPrefix))
	return s
}

// Validate checks invariants on ValidationSettings.
func (s ValidationSettings) Validate() error {
	if err := validateRepoVariant("real_cls", s.RealCls.ModelID, s.RealCls.ModelRevision, s.RealCls.ModelVariant); err != nil {
		return err
	}
	if err := ValidateThreshold(s.RealCls.RealThreshold); err != nil {
		return &ValidationError{Field: "real_cls.real_threshold", Message: err.Error()}
	}
	if err := validateRepoVariant("classification", s.Classification.ModelID, s.Classification.ModelRevision, s.Classification.ModelVariant); err != nil {
		return err
	}
	if err := ValidateThreshold(s.Classification.NotPaintingThreshold); err != nil {
		return &ValidationError{Field: "classification.not_painting_threshold", Message: err.Error()}
	}
	switch s.Classification.TagCategory {
	case "general", "character", "copyright", "style", "artist", "meta", "rating":
	default:
		return &ValidationError{Field: "classification.tag_category", Message: "invalid tag category"}
	}
	if strings.ContainsAny(s.Classification.TagPrefix, " \t\r\n") {
		return &ValidationError{Field: "classification.tag_prefix", Message: "must not contain whitespace"}
	}
	return nil
}

// ShouldRunRealCls determines whether anime_real_cls should execute for an image.
// Defaults to true whenever globally enabled unless overridden per-import/source or disabled for manual uploads.
func (s ValidationSettings) ShouldRunRealCls(imageOverride *bool, isManualUpload bool) bool {
	if !s.RealCls.Enabled {
		return false
	}
	if imageOverride != nil {
		return *imageOverride
	}
	if isManualUpload {
		return s.RealCls.RunOnManualUpload
	}
	return true
}

func validateRepoVariant(prefix, modelID, rev, variant string) error {
	if modelID == "" || strings.ContainsAny(modelID, "\r\n\t ") {
		return &ValidationError{Field: prefix + ".model_id", Message: "must be a valid Hugging Face repo ID"}
	}
	if rev == "" || strings.ContainsAny(rev, "\r\n\t ") {
		return &ValidationError{Field: prefix + ".model_revision", Message: "must not contain whitespace"}
	}
	if variant == "" || strings.Contains(variant, "..") || strings.HasPrefix(variant, "/") || strings.ContainsAny(variant, "\\\r\n\t ") {
		return &ValidationError{Field: prefix + ".model_variant", Message: "must be a valid model variant folder name"}
	}
	return nil
}

// Normalize fills defaults and clones maps/pointers for ImporterSettings.
func (s ImporterSettings) Normalize() ImporterSettings {
	if s.DefaultMaxItemsPerRun < 0 {
		s.DefaultMaxItemsPerRun = DefaultImporterMaxItemsPerRun
	}
	if s.DefaultAbortAfterSkips < 0 {
		s.DefaultAbortAfterSkips = DefaultImporterAbortAfterSkips
	}
	if s.RunTimeoutMinutes < 0 {
		s.RunTimeoutMinutes = DefaultImporterRunTimeoutMinutes
	}
	sites := make(map[string]SiteImportConfig, len(s.SiteConfigs))
	for k, v := range s.SiteConfigs {
		norm := strings.ToLower(strings.TrimSpace(k))
		if norm == "" {
			continue
		}
		sites[norm] = SiteImportConfig{
			DefaultCookieProfile: strings.TrimSpace(v.DefaultCookieProfile),
			SleepMinSec:          cloneFloatPtr(v.SleepMinSec),
			SleepMaxSec:          cloneFloatPtr(v.SleepMaxSec),
			SleepRequestMinSec:   cloneFloatPtr(v.SleepRequestMinSec),
			SleepRequestMaxSec:   cloneFloatPtr(v.SleepRequestMaxSec),
		}
	}
	s.SiteConfigs = sites
	return s
}

// Validate checks invariants on ImporterSettings.
func (s ImporterSettings) Validate() error {
	if s.DefaultMaxItemsPerRun < 0 {
		return &ValidationError{Field: "default_max_items_per_run", Message: "must be >= 0"}
	}
	if s.DefaultAbortAfterSkips < 0 {
		return &ValidationError{Field: "default_abort_after_skips", Message: "must be >= 0"}
	}
	if s.DefaultSleepMinSec < 0 || s.DefaultSleepMaxSec < s.DefaultSleepMinSec {
		return &ValidationError{Field: "default_sleep_max_sec", Message: "must be >= default_sleep_min_sec >= 0"}
	}
	if s.DefaultSleepRequestMinSec < 0 || s.DefaultSleepRequestMaxSec < s.DefaultSleepRequestMinSec {
		return &ValidationError{Field: "default_sleep_request_max_sec", Message: "must be >= default_sleep_request_min_sec >= 0"}
	}
	if s.RunTimeoutMinutes < 0 || s.RunTimeoutMinutes > 24*60 {
		return &ValidationError{Field: "run_timeout_minutes", Message: "must be between 0 (unlimited) and 1440"}
	}
	for site, sc := range s.SiteConfigs {
		if sc.SleepMinSec != nil && *sc.SleepMinSec < 0 {
			return &ValidationError{Field: "site_configs." + site + ".sleep_min_sec", Message: "must be >= 0"}
		}
		if sc.SleepMinSec != nil && sc.SleepMaxSec != nil && *sc.SleepMaxSec < *sc.SleepMinSec {
			return &ValidationError{Field: "site_configs." + site + ".sleep_max_sec", Message: "must be >= sleep_min_sec"}
		}
		if sc.SleepRequestMinSec != nil && *sc.SleepRequestMinSec < 0 {
			return &ValidationError{Field: "site_configs." + site + ".sleep_request_min_sec", Message: "must be >= 0"}
		}
		if sc.SleepRequestMinSec != nil && sc.SleepRequestMaxSec != nil && *sc.SleepRequestMaxSec < *sc.SleepRequestMinSec {
			return &ValidationError{Field: "site_configs." + site + ".sleep_request_max_sec", Message: "must be >= sleep_request_min_sec"}
		}
	}
	return nil
}

// Normalize fills defaults for TrashSettings.
func (s TrashSettings) Normalize() TrashSettings {
	if s.RetentionDays <= 0 {
		s.RetentionDays = DefaultTrashRetentionDays
	}
	s.Scope = strings.ToLower(strings.TrimSpace(s.Scope))
	if s.Scope == "" {
		s.Scope = DefaultTrashPurgeScope
	}
	return s
}

// Validate checks invariants on TrashSettings.
func (s TrashSettings) Validate() error {
	if s.RetentionDays < 1 || s.RetentionDays > 3650 {
		return &ValidationError{Field: "retention_days", Message: "must be between 1 and 3650"}
	}
	switch s.Scope {
	case TrashPurgeScopeAuto, TrashPurgeScopeAll:
	default:
		return &ValidationError{Field: "scope", Message: "must be 'auto' or 'all'"}
	}
	return nil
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
		Validation:           s.Validation.Normalize(),
		ValidationIsDefault:  s.ValidationIsDefault,
		ValidationUpdatedAt:  cloneTimePtr(s.ValidationUpdatedAt),
		Importer:             s.Importer.Normalize(),
		ImporterIsDefault:    s.ImporterIsDefault,
		ImporterUpdatedAt:    cloneTimePtr(s.ImporterUpdatedAt),
		Trash:                s.Trash.Normalize(),
		TrashIsDefault:       s.TrashIsDefault,
		TrashUpdatedAt:       cloneTimePtr(s.TrashUpdatedAt),
	}
}
