package events

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	// ChannelAppSettingsChanged is the PostgreSQL LISTEN/NOTIFY channel for global app_settings changes.
	ChannelAppSettingsChanged = "app_settings_changed"
	// ChannelImportSourcesChanged is the PostgreSQL LISTEN/NOTIFY channel for periodic import_sources changes.
	ChannelImportSourcesChanged = "import_sources_changed"
	// ChannelImageEvents is the PostgreSQL LISTEN/NOTIFY channel for image processing progress events.
	ChannelImageEvents = "image_events"
	// ChannelImportEvents is the PostgreSQL LISTEN/NOTIFY channel for gallery-dl import progress events.
	ChannelImportEvents = "import_events"

	// MaxNotifyPayloadBytes keeps JSON payloads safely below PostgreSQL's 8000-byte NOTIFY limit.
	MaxNotifyPayloadBytes = 7900
)

const (
	EventImageUploaded           = "image.uploaded"
	EventImageVariantsStarted    = "image.variants.started"
	EventImageVariantsReady      = "image.variants.ready"
	EventImageVariantsFailed     = "image.variants.failed"
	EventImageValidationStarted  = "image.validation.started"
	EventImageValidationPassed   = "image.validation.passed"
	EventImageValidationRejected = "image.validation.rejected"
	EventImageValidationFailed   = "image.validation.failed"
	EventImageTaggingStarted     = "image.tagging.started"
	EventImageTaggingReady       = "image.tagging.ready"
	EventImageTaggingFailed      = "image.tagging.failed"

	EventImportStarted   = "import.started"
	EventImportProgress  = "import.progress"
	EventImportCompleted = "import.completed"
	EventImportFailed    = "import.failed"
)

// ImageEvent describes a lifecycle transition for an uploaded image across API and workers.
type ImageEvent struct {
	Type           string     `json:"type"`
	ImageID        uuid.UUID  `json:"image_id"`
	ImportRunID    *uuid.UUID `json:"import_run_id,omitempty"`
	Filename       string     `json:"filename,omitempty"`
	Timestamp      time.Time  `json:"ts"`
	Attempt        int        `json:"attempt,omitempty"`
	HasThumbHash   bool       `json:"has_thumbhash,omitempty"`
	TagCount       int        `json:"tag_count,omitempty"`
	Classification string     `json:"classification,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	Score          *float32   `json:"score,omitempty"`
	Trashed        bool       `json:"trashed,omitempty"`
	Error          string     `json:"error,omitempty"`
}

// ImportEvent describes lifecycle progress for a gallery-dl URL or periodic source import run.
type ImportEvent struct {
	Type            string     `json:"type"`
	RunID           uuid.UUID  `json:"run_id"`
	SourceID        *uuid.UUID `json:"source_id,omitempty"`
	TargetURL       string     `json:"target_url,omitempty"`
	Timestamp       time.Time  `json:"ts"`
	DiscoveredCount int        `json:"discovered_count,omitempty"`
	ImportedCount   int        `json:"imported_count,omitempty"`
	SkippedCount    int        `json:"skipped_count,omitempty"`
	FailedCount     int        `json:"failed_count,omitempty"`
	AbortedEarly    bool       `json:"aborted_early,omitempty"`
	Error           string     `json:"error,omitempty"`
}

// SSEEvent is a serialized event dispatched to connected Server-Sent Events clients.
type SSEEvent struct {
	Event string
	Data  []byte
}

// MarshalImageEvent fills a UTC timestamp when omitted and serializes the event as JSON.
func MarshalImageEvent(ev ImageEvent) ([]byte, error) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	return json.Marshal(ev)
}

// MarshalImportEvent fills a UTC timestamp when omitted and serializes the import event as JSON.
func MarshalImportEvent(ev ImportEvent) ([]byte, error) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	return json.Marshal(ev)
}
