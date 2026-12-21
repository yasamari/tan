package events

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	// ChannelAppSettingsChanged is the PostgreSQL LISTEN/NOTIFY channel for global app_settings changes.
	ChannelAppSettingsChanged = "app_settings_changed"
	// ChannelImageEvents is the PostgreSQL LISTEN/NOTIFY channel for image processing progress events.
	ChannelImageEvents = "image_events"

	// MaxNotifyPayloadBytes keeps JSON payloads safely below PostgreSQL's 8000-byte NOTIFY limit.
	MaxNotifyPayloadBytes = 7900
)

const (
	EventImageUploaded        = "image.uploaded"
	EventImageVariantsStarted = "image.variants.started"
	EventImageVariantsReady   = "image.variants.ready"
	EventImageVariantsFailed  = "image.variants.failed"
	EventImageTaggingStarted  = "image.tagging.started"
	EventImageTaggingReady    = "image.tagging.ready"
	EventImageTaggingFailed   = "image.tagging.failed"
)

// ImageEvent describes a lifecycle transition for an uploaded image across API and workers.
type ImageEvent struct {
	Type         string    `json:"type"`
	ImageID      uuid.UUID `json:"image_id"`
	Filename     string    `json:"filename,omitempty"`
	Timestamp    time.Time `json:"ts"`
	Attempt      int       `json:"attempt,omitempty"`
	HasThumbHash bool      `json:"has_thumbhash,omitempty"`
	TagCount     int       `json:"tag_count,omitempty"`
	Error        string    `json:"error,omitempty"`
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
