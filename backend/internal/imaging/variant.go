package imaging

import (
	"errors"
	"fmt"
	"path"

	"github.com/google/uuid"
)

// VariantKind identifies a derived image variant kind.
type VariantKind string

const (
	VariantKindThumbnail VariantKind = "thumbnail"
	VariantKindPreview   VariantKind = "preview"
)

// VariantMimeType is the MIME type of generated image variants.
const VariantMimeType = "image/webp"

// VariantKey validates kind and builds the slash-separated storage key for a generated WebP variant.
func VariantKey(kind VariantKind, sha256Hex string, imageID uuid.UUID) (string, error) {
	switch kind {
	case VariantKindThumbnail, VariantKindPreview:
	default:
		return "", fmt.Errorf("invalid variant kind %q", kind)
	}
	if len(sha256Hex) < 4 {
		return "", errors.New("sha256 digest must be at least 4 characters")
	}
	return path.Join("variants", string(kind), sha256Hex[0:2], sha256Hex[2:4], imageID.String()+".webp"), nil
}
