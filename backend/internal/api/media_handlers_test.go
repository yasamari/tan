package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/samber/do/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestAPI_UploadImage(t *testing.T) {
	const maxBytes = 1024
	harness := setupTestRouter(t, config.Config{
		AllowRegistration: true,
		StorageDir:        t.TempDir(),
		MaxUploadBytes:    maxBytes,
		EnableAPI:         true,
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	pngBytes := testutil.EncodePNG(t, 2, 3)

	// Unauthenticated upload returns 401
	unauthRec := doMultipartUpload(t, h, "sample.png", pngBytes)
	require.Equal(t, http.StatusUnauthorized, unauthRec.Code)

	// Register and capture session cookie
	regRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "uploader",
		"password": "super-secret-password",
	})
	require.Equal(t, http.StatusCreated, regRec.Code, regRec.Body.String())
	cookie := findCookie(regRec.Result().Cookies(), "tan_session")
	require.NotNil(t, cookie)

	// Valid PNG upload succeeds with 201 and writes file on disk
	okRec := doMultipartUpload(t, h, "sample.png", pngBytes, cookie)
	require.Equal(t, http.StatusCreated, okRec.Code, okRec.Body.String())

	var resp api.ImageResponse
	require.NoError(t, json.Unmarshal(okRec.Body.Bytes(), &resp))
	assert.Equal(t, "image/png", resp.MimeType)
	require.NotNil(t, resp.Width)
	assert.Equal(t, 2, *resp.Width)
	require.NotNil(t, resp.Height)
	assert.Equal(t, 3, *resp.Height)

	images := harness.ImageRepo.Images()
	require.Len(t, images, 1)

	reader, err := store.Open(images[0].StoragePath)
	require.NoError(t, err)
	diskData, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	assert.Equal(t, pngBytes, diskData)

	// Corrupted image payload with valid PNG header returns 422
	corruptRec := doMultipartUpload(t, h, "corrupt.png", []byte("\x89PNG\r\n\x1a\ncorrupted-payload"), cookie)
	assert.Equal(t, http.StatusUnprocessableEntity, corruptRec.Code)

	// Unsupported media type returns 415
	badTypeRec := doMultipartUpload(t, h, "fake.png", []byte("<html>not an image</html>"), cookie)
	assert.Equal(t, http.StatusUnsupportedMediaType, badTypeRec.Code)

	// Oversized file returns 413
	oversized := append(bytes.Clone(pngBytes), make([]byte, maxBytes)...)
	tooLargeRec := doMultipartUpload(t, h, "huge.png", oversized, cookie)
	assert.Equal(t, http.StatusRequestEntityTooLarge, tooLargeRec.Code)
}
