package events

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHubBroadcastAndShutdown(t *testing.T) {
	hub := NewHub(nil)

	ch1, unsub1 := hub.Subscribe()
	defer unsub1()
	ch2, unsub2 := hub.Subscribe()
	defer unsub2()

	assert.Equal(t, 2, hub.ClientCount())

	imgID := uuid.New()
	raw, err := MarshalImageEvent(ImageEvent{
		Type:     EventImageVariantsReady,
		ImageID:  imgID,
		Filename: "sample.png",
	})
	require.NoError(t, err)

	hub.HandleImageEvent(t.Context(), string(raw))

	for _, ch := range []<-chan SSEEvent{ch1, ch2} {
		select {
		case ev := <-ch:
			assert.Equal(t, EventImageVariantsReady, ev.Event)
			assert.Contains(t, string(ev.Data), imgID.String())
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for broadcast event")
		}
	}

	require.NoError(t, hub.Shutdown(t.Context()))
	assert.Equal(t, 0, hub.ClientCount())

	_, open := <-ch1
	assert.False(t, open)
	_, open = <-ch2
	assert.False(t, open)
}

func TestListenerDispatchAndChannels(t *testing.T) {
	listener := NewListener(nil, nil)

	var got []string
	listener.Subscribe(ChannelAppSettingsChanged, func(_ context.Context, payload string) {
		got = append(got, "settings:"+payload)
	})
	listener.Subscribe(ChannelImageEvents, func(_ context.Context, payload string) {
		got = append(got, "image:"+payload)
	})

	assert.Equal(t, []string{ChannelAppSettingsChanged, ChannelImageEvents}, listener.channels())

	listener.dispatch(t.Context(), ChannelAppSettingsChanged, "tagger")
	listener.dispatch(t.Context(), ChannelImageEvents, `{"type":"image.uploaded"}`)
	listener.dispatch(t.Context(), "unknown", "ignored")

	assert.Equal(t, []string{
		"settings:tagger",
		`image:{"type":"image.uploaded"}`,
	}, got)
}
