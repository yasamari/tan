package settings

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	KeyTagger     = "tagger"
	KeyUpload     = "upload"
	NotifyChannel = "app_settings_changed"

	DefaultTaggerModelID       = "yasamari/pixai-tagger-v1.0-onnx"
	DefaultTaggerModelRevision = "main"
	DefaultTaggerModelFile     = "model.onnx"
	DefaultMaxUploadBytes      = int64(50 * 1024 * 1024)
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

// Snapshot is an immutable point-in-time view of all effective global settings.
type Snapshot struct {
	Tagger          TaggerSettings
	TaggerIsDefault bool
	TaggerUpdatedAt *time.Time

	Upload          UploadSettings
	UploadIsDefault bool
	UploadUpdatedAt *time.Time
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

// DefaultSnapshot returns a Snapshot populated with built-in defaults.
func DefaultSnapshot() Snapshot {
	return Snapshot{
		Tagger:          DefaultTaggerSettings(),
		TaggerIsDefault: true,
		Upload:          DefaultUploadSettings(),
		UploadIsDefault: true,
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
		Tagger:          s.Tagger.Normalize(),
		TaggerIsDefault: s.TaggerIsDefault,
		TaggerUpdatedAt: cloneTimePtr(s.TaggerUpdatedAt),
		Upload:          s.Upload,
		UploadIsDefault: s.UploadIsDefault,
		UploadUpdatedAt: cloneTimePtr(s.UploadUpdatedAt),
	}
}
