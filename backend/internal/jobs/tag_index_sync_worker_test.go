package jobs

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/settings"
	"github.com/yasamari/tan/backend/internal/tagindex"
)

type staticTagIndexSettings struct {
	cfg settings.TagIndexSettings
}

func (s staticTagIndexSettings) TagIndexSettings() settings.TagIndexSettings {
	return s.cfg
}

type fakeTagIndexRepo struct {
	state    *db.TagIndexSyncState
	replaced *db.ReplaceTagIndexParams
	err      error
}

func (f *fakeTagIndexRepo) GetSyncState(_ context.Context, _ string) (*db.TagIndexSyncState, error) {
	return f.state, f.err
}

func (f *fakeTagIndexRepo) GetLatestSyncState(_ context.Context) (*db.TagIndexSyncState, error) {
	return f.state, f.err
}

func (f *fakeTagIndexRepo) ReplaceTagIndex(_ context.Context, params db.ReplaceTagIndexParams) error {
	if f.err != nil {
		return f.err
	}
	cp := params
	f.replaced = &cp
	return nil
}

func buildMinimalDBIXBundle() []byte {
	var names, i18nBuf, searchBuf, table bytes.Buffer
	names.WriteString("hatsune_miku")

	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], 2)
	i18nBuf.Write(tmp[:n])
	// ja
	i18nBuf.WriteByte(2)
	m := binary.PutUvarint(tmp[:], uint64(len("初音ミク")))
	i18nBuf.Write(tmp[:m])
	i18nBuf.WriteString("初音ミク")
	// en
	i18nBuf.WriteByte(3)
	m = binary.PutUvarint(tmp[:], uint64(len("Hatsune Miku")))
	i18nBuf.Write(tmp[:m])
	i18nBuf.WriteString("Hatsune Miku")

	searchBuf.WriteString("hatsune_miku\x1f初音ミク\x1f初音みく\x1fhatsune miku\n")

	var rec [24]byte
	binary.LittleEndian.PutUint32(rec[0:4], 0)
	rec[4] = byte(len("hatsune_miku"))
	rec[5] = 4
	binary.LittleEndian.PutUint32(rec[19:23], 0)
	table.Write(rec[:])

	tableOff := uint32(64)
	namesOff := tableOff + uint32(table.Len())
	i18nOff := namesOff + uint32(names.Len())
	searchOff := i18nOff + uint32(i18nBuf.Len())
	searchLen := uint32(searchBuf.Len())
	valuesOff := searchOff + searchLen

	var hdr [64]byte
	copy(hdr[0:4], tagindex.Magic)
	binary.LittleEndian.PutUint16(hdr[4:6], tagindex.SupportedVersion)
	binary.LittleEndian.PutUint32(hdr[6:10], 1)
	binary.LittleEndian.PutUint32(hdr[16:20], tableOff)
	binary.LittleEndian.PutUint32(hdr[20:24], tableOff)
	binary.LittleEndian.PutUint32(hdr[24:28], tableOff)
	binary.LittleEndian.PutUint32(hdr[28:32], namesOff)
	binary.LittleEndian.PutUint32(hdr[32:36], i18nOff)
	binary.LittleEndian.PutUint32(hdr[36:40], searchOff)
	binary.LittleEndian.PutUint32(hdr[40:44], searchLen)
	binary.LittleEndian.PutUint32(hdr[44:48], valuesOff)
	binary.LittleEndian.PutUint32(hdr[54:58], 20261220)

	var out bytes.Buffer
	out.Write(hdr[:])
	out.Write(table.Bytes())
	out.Write(names.Bytes())
	out.Write(i18nBuf.Bytes())
	out.Write(searchBuf.Bytes())
	return out.Bytes()
}

func TestSyncTagIndexWorker_Work(t *testing.T) {
	bundle := buildMinimalDBIXBundle()
	var gotIfNoneMatch []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inm := r.Header.Get("If-None-Match")
		gotIfNoneMatch = append(gotIfNoneMatch, inm)
		if inm == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", "Sun, 20 Dec 2026 03:40:50 GMT")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bundle)
	}))
	defer srv.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := &fakeTagIndexRepo{}
	worker := NewSyncTagIndexWorker(
		repo,
		tagindex.NewFetcher(srv.Client()),
		staticTagIndexSettings{cfg: settings.TagIndexSettings{
			Enabled:             true,
			SyncIntervalMinutes: 24 * 60,
			BundleURL:           srv.URL,
			JaSupplementURL:     "",
		}},
		logger,
	)

	// Initial sync downloads and replaces.
	require.NoError(t, worker.Work(context.Background(), &river.Job[SyncTagIndexArgs]{
		JobRow: &rivertype.JobRow{ID: 1},
		Args:   SyncTagIndexArgs{Force: false},
	}))
	require.NotNil(t, repo.replaced)
	require.Equal(t, `"v1"`, repo.replaced.ETag)
	require.Equal(t, 20261220, repo.replaced.BuiltDate)
	require.Equal(t, 1, repo.replaced.TagCount)
	require.Len(t, repo.replaced.Translations, 1)
	require.Equal(t, "ja", repo.replaced.Translations[0].Lang)
	require.Equal(t, "初音ミク", repo.replaced.Translations[0].Label)
	require.Len(t, repo.replaced.Aliases, 1)

	// Subsequent non-forced sync hits 304 and skips DB replacement.
	repo.state = &db.TagIndexSyncState{SourceURL: srv.URL, ETag: `"v1"`}
	repo.replaced = nil
	require.NoError(t, worker.Work(context.Background(), &river.Job[SyncTagIndexArgs]{
		JobRow: &rivertype.JobRow{ID: 2},
		Args:   SyncTagIndexArgs{Force: false},
	}))
	require.Nil(t, repo.replaced)

	// Forced sync ignores ETag and re-imports.
	require.NoError(t, worker.Work(context.Background(), &river.Job[SyncTagIndexArgs]{
		JobRow: &rivertype.JobRow{ID: 3},
		Args:   SyncTagIndexArgs{Force: true},
	}))
	require.NotNil(t, repo.replaced)
	require.Equal(t, []string{"", `"v1"`, ""}, gotIfNoneMatch)
}
