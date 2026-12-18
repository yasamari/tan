package testutil

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
)

// StoredOriginal describes an original image seeded into storage for tests.
type StoredOriginal struct {
	StoragePath string
	MimeType    string
	SizeBytes   int64
	SHA256      string
	Width       int
	Height      int
}

// StoreOriginal writes image data into store and returns metadata equivalent to an uploaded original.
func StoreOriginal(t *testing.T, store storage.Store, id uuid.UUID, data []byte) *StoredOriginal {
	t.Helper()
	imaging.Startup(nil)

	mimeType, ext, ok := imaging.DetectImage(data)
	require.True(t, ok, "test image MIME type not detected")

	staged, err := store.Stage()
	require.NoError(t, err)
	defer staged.Discard()

	_, err = staged.Write(data)
	require.NoError(t, err)

	meta, err := imaging.Inspect(bytes.NewReader(data))
	require.NoError(t, err)

	sum := sha256.Sum256(data)
	sumHex := hex.EncodeToString(sum[:])
	key := path.Join("originals", sumHex[0:2], sumHex[2:4], id.String()+ext)
	sizeBytes, err := staged.Commit(key)
	require.NoError(t, err)

	return &StoredOriginal{
		StoragePath: key,
		MimeType:    mimeType,
		SizeBytes:   sizeBytes,
		SHA256:      sumHex,
		Width:       meta.Width,
		Height:      meta.Height,
	}
}

// StoreVariant writes variant bytes into store under the canonical variant key for kind.
func StoreVariant(
	t *testing.T,
	store storage.Store,
	kind imaging.VariantKind,
	sha256Hex string,
	imageID uuid.UUID,
	data []byte,
) (key string, sizeBytes int64) {
	t.Helper()

	key, err := imaging.VariantKey(kind, sha256Hex, imageID)
	require.NoError(t, err)

	staged, err := store.Stage()
	require.NoError(t, err)
	defer staged.Discard()

	_, err = staged.Write(data)
	require.NoError(t, err)

	sizeBytes, err = staged.Commit(key)
	require.NoError(t, err)
	return key, sizeBytes
}
