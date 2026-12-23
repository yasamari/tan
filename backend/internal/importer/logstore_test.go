package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactLogLine(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "postgres uri credentials",
			in:   "connecting to postgresql://tan_user:supersecret@db.internal:5432/tan",
			want: "connecting to postgresql://***:***@db.internal:5432/tan",
		},
		{
			name: "authorization bearer header",
			in:   "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.secret.sig",
			want: "Authorization: Bearer [REDACTED]",
		},
		{
			name: "cookie header",
			in:   "Cookie: auth_token=abc123; ct0=def456",
			want: "Cookie: [REDACTED]",
		},
		{
			name: "inline tokens",
			in:   "refresh-token=my_secret_refresh api_key=xyz987",
			want: "refresh-token=[REDACTED] api_key=[REDACTED]",
		},
		{
			name: "normal log line unchanged",
			in:   "[twitter][warning] Waiting until 15:00:00 for rate limit reset",
			want: "[twitter][warning] Waiting until 15:00:00 for rate limit reset",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, RedactLogLine(tc.in))
		})
	}
}

func TestRunLogWriteAndReadIncremental(t *testing.T) {
	dir := t.TempDir()
	runID := uuid.New()

	// Missing log returns Exists=false without error.
	missing, err := ReadRunLog(dir, runID, nil, 1024)
	require.NoError(t, err)
	assert.False(t, missing.Exists)

	w, err := OpenRunLog(dir, runID)
	require.NoError(t, err)
	w.WriteLine("stdout", "downloads/twitter/0001_test.jpg")
	w.WriteLine("stderr", "[twitter][warning] Waiting for rate limit postgresql://u:p@localhost/tan")

	// Tail read returns both lines with secret redacted.
	chunk1, err := ReadRunLog(dir, runID, nil, 4096)
	require.NoError(t, err)
	assert.True(t, chunk1.Exists)
	assert.Equal(t, int64(0), chunk1.Offset)
	assert.False(t, chunk1.Truncated)
	assert.False(t, chunk1.HasMore)
	assert.Contains(t, chunk1.Content, "[stdout] downloads/twitter/0001_test.jpg")
	assert.Contains(t, chunk1.Content, "postgresql://***:***@localhost/tan")
	assert.NotContains(t, chunk1.Content, "u:p@")

	// Incremental poll from NextOffset returns only newly appended lines.
	w.WriteLine("stdout", "# downloads/twitter/0002_skip.jpg")
	require.NoError(t, w.Close())

	offset := chunk1.NextOffset
	chunk2, err := ReadRunLog(dir, runID, &offset, 4096)
	require.NoError(t, err)
	assert.True(t, chunk2.Exists)
	assert.Equal(t, chunk1.NextOffset, chunk2.Offset)
	assert.Equal(t, chunk2.TotalBytes, chunk2.NextOffset)
	assert.False(t, chunk2.HasMore)
	assert.Contains(t, chunk2.Content, "[stdout] # downloads/twitter/0002_skip.jpg")
	assert.NotContains(t, chunk2.Content, "0001_test.jpg")
}

func TestReadRunLogTailAlignsToLineBoundary(t *testing.T) {
	dir := t.TempDir()
	runID := uuid.New()

	w, err := OpenRunLog(dir, runID)
	require.NoError(t, err)
	for i := 0; i < 20; i++ {
		w.WriteLine("stdout", "line-"+strings.Repeat("x", 40))
	}
	require.NoError(t, w.Close())

	chunk, err := ReadRunLog(dir, runID, nil, 150)
	require.NoError(t, err)
	assert.True(t, chunk.Exists)
	assert.True(t, chunk.Truncated)
	assert.False(t, chunk.HasMore)
	assert.True(t, strings.HasPrefix(chunk.Content, "20"), "tail chunk should align to timestamp line start, got: %q", chunk.Content)
}

func TestSweepOldLogs(t *testing.T) {
	dir := t.TempDir()
	oldFile := filepath.Join(dir, uuid.New().String()+".log")
	newFile1 := filepath.Join(dir, uuid.New().String()+".log")
	newFile2 := filepath.Join(dir, uuid.New().String()+".log")
	require.NoError(t, os.WriteFile(oldFile, []byte("old"), 0o600))
	require.NoError(t, os.WriteFile(newFile1, []byte("new1"), 0o600))
	require.NoError(t, os.WriteFile(newFile2, []byte("new2"), 0o600))

	past := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(oldFile, past, past))
	mid := time.Now().Add(-1 * time.Hour)
	require.NoError(t, os.Chtimes(newFile1, mid, mid))

	removed := SweepOldLogs(dir, 24*time.Hour, 1)
	assert.Equal(t, 2, removed)
	_, err := os.Stat(oldFile)
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(newFile1)
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(newFile2)
	assert.NoError(t, err)
}
