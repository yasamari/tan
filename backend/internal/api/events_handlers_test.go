package api_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/events"
)

func TestAPI_EventsSSE(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{
			EnableAPI: true,
		},
	})
	h := harness.Router.Handler

	t.Run("requires authentication", func(t *testing.T) {
		rec := doJSON(t, h, http.MethodGet, "/api/v1/events", nil)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("streams ready and broadcast events", func(t *testing.T) {
		cookie := loginTestUser(t, h)
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
		require.NoError(t, err)
		req.AddCookie(cookie)

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")
		assert.Equal(t, "no", resp.Header.Get("X-Accel-Buffering"))

		reader := bufio.NewReader(resp.Body)
		line1, err := reader.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "event: ready\n", line1)
		line2, err := reader.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "data: {}\n", line2)
		_, err = reader.ReadString('\n')
		require.NoError(t, err)

		imgID := uuid.New()
		payload, err := events.MarshalImageEvent(events.ImageEvent{
			Type:     events.EventImageVariantsReady,
			ImageID:  imgID,
			Filename: "test.png",
		})
		require.NoError(t, err)
		harness.EventHub.HandleImageEvent(t.Context(), string(payload))

		evLine, err := reader.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "event: image.variants.ready\n", evLine)

		dataLine, err := reader.ReadString('\n')
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(dataLine, "data: "))
		assert.Contains(t, dataLine, imgID.String())
	})
}
