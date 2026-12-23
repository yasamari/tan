package importer

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	defaultRunLogLimit    = 64 * 1024
	maxRunLogLimit        = 256 * 1024
	maxRunLogBytes        = 32 * 1024 * 1024
	defaultLogMaxAge      = 30 * 24 * time.Hour
	defaultLogMaxFiles    = 500
	logTruncatedMarker    = "[system] log truncated: reached 32 MiB per-run limit\n"
)

var logRedactionRules = []struct {
	re   *regexp.Regexp
	repl string
}{
	// PostgreSQL connection URIs (e.g. postgresql://user:pass@host/db)
	{
		re:   regexp.MustCompile(`(?i)\b(postgres(?:ql)?://)([^:@/\s]+):([^@/\s]+)@`),
		repl: `${1}***:***@`,
	},
	// HTTP Authorization header values
	{
		re:   regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*(?:bearer|basic|token)\s+)\S+`),
		repl: `${1}[REDACTED]`,
	},
	// HTTP Cookie header line
	{
		re:   regexp.MustCompile(`(?i)\b((?:set-)?cookie\s*:\s*).*`),
		repl: `${1}[REDACTED]`,
	},
	// Common session/API secret query or key-value tokens
	{
		re:   regexp.MustCompile(`(?i)\b((?:auth_token|ct0|refresh[_-]token|access[_-]token|api[_-]key|client[_-]secret|password)\s*[:=]\s*["']?)[^\s"',;]+`),
		repl: `${1}[REDACTED]`,
	},
}

// RedactLogLine strips credentials and secret tokens from a single gallery-dl log line.
func RedactLogLine(line string) string {
	out := line
	for _, rule := range logRedactionRules {
		out = rule.re.ReplaceAllString(out, rule.repl)
	}
	return out
}

// RunLogChunk represents a byte-range slice of a per-run gallery-dl log file.
type RunLogChunk struct {
	Content    string
	Offset     int64
	NextOffset int64
	TotalBytes int64
	Truncated  bool
	HasMore    bool
	Exists     bool
}

// RunLogResult pairs a log chunk with the owning import run's current status.
type RunLogResult struct {
	RunID  uuid.UUID
	Status string
	Chunk  RunLogChunk
}

// RunLogWriter appends timestamped, secret-redacted gallery-dl stdout/stderr lines
// to a per-run log file under the shared storage directory.
type RunLogWriter struct {
	mu        sync.Mutex
	file      *os.File
	buf       *bufio.Writer
	written   int64
	truncated bool
	closed    bool
}

// runLogPath returns the canonical log file path for runID under logDir.
func runLogPath(logDir string, runID uuid.UUID) string {
	return filepath.Join(logDir, runID.String()+".log")
}

// OpenRunLog creates or opens the per-run log file for appending.
func OpenRunLog(logDir string, runID uuid.UUID) (*RunLogWriter, error) {
	dir := strings.TrimSpace(logDir)
	if dir == "" {
		return nil, fmt.Errorf("log directory is empty")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create import log dir: %w", err)
	}
	path := runLogPath(dir, runID)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open import run log: %w", err)
	}
	var existingSize int64
	if info, statErr := f.Stat(); statErr == nil {
		existingSize = info.Size()
	}
	return &RunLogWriter{
		file:    f,
		buf:     bufio.NewWriterSize(f, 8*1024),
		written: existingSize,
	}, nil
}

// WriteLine writes one formatted log line and flushes immediately so live tail readers see it.
func (w *RunLogWriter) WriteLine(stream, line string) {
	if w == nil {
		return
	}
	clean := strings.TrimRight(line, "\r\n")
	if clean == "" {
		return
	}
	redacted := RedactLogLine(clean)
	entry := fmt.Sprintf("%s [%s] %s\n", time.Now().UTC().Format(time.RFC3339), stream, redacted)

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.truncated {
		return
	}
	if w.written+int64(len(entry)) > maxRunLogBytes {
		w.truncated = true
		n, _ := w.buf.WriteString(time.Now().UTC().Format(time.RFC3339) + " " + logTruncatedMarker)
		w.written += int64(n)
		_ = w.buf.Flush()
		return
	}
	n, _ := w.buf.WriteString(entry)
	w.written += int64(n)
	_ = w.buf.Flush()
}

// Close flushes and closes the underlying log file.
func (w *RunLogWriter) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	flushErr := w.buf.Flush()
	closeErr := w.file.Close()
	if flushErr != nil {
		return flushErr
	}
	return closeErr
}

// ReadRunLog reads a chunk of a run's log file.
// When offset is nil, tail mode is used and the last limit bytes are returned (aligned to a line boundary).
// When offset is non-nil, up to limit bytes starting at *offset are returned for incremental polling.
func ReadRunLog(logDir string, runID uuid.UUID, offset *int64, limit int) (*RunLogChunk, error) {
	dir := strings.TrimSpace(logDir)
	if dir == "" {
		return &RunLogChunk{Exists: false}, nil
	}
	if limit <= 0 {
		limit = defaultRunLogLimit
	}
	if limit > maxRunLogLimit {
		limit = maxRunLogLimit
	}

	path := runLogPath(dir, runID)
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &RunLogChunk{Exists: false}, nil
		}
		return nil, fmt.Errorf("open import run log: %w", err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat import run log: %w", err)
	}
	total := info.Size()
	if total == 0 {
		return &RunLogChunk{
			Exists:     true,
			TotalBytes: 0,
		}, nil
	}

	var start int64
	tailMode := offset == nil
	if tailMode {
		start = max(int64(0), total-int64(limit))
	} else {
		start = *offset
		if start < 0 {
			start = 0
		}
		if start >= total {
			return &RunLogChunk{
				Exists:     true,
				Offset:     total,
				NextOffset: total,
				TotalBytes: total,
				Truncated:  total > 0,
				HasMore:    false,
			}, nil
		}
	}

	readLen := min(int64(limit), total-start)
	buf := make([]byte, readLen)
	n, err := f.ReadAt(buf, start)
	if err != nil && err != io.EOF {
		return nil, fmt.Errorf("read import run log: %w", err)
	}
	buf = buf[:n]

	// In tail mode, if we started mid-file, skip past the partial first line so output starts cleanly.
	if tailMode && start > 0 {
		if nl := bytes.IndexByte(buf, '\n'); nl >= 0 && nl+1 < len(buf) {
			start += int64(nl + 1)
			buf = buf[nl+1:]
		}
	}

	// Avoid splitting a multi-byte UTF-8 rune at the end when more bytes follow.
	nextOffset := start + int64(len(buf))
	if nextOffset < total {
		trimmed := trimIncompleteTrailingUTF8(buf)
		if len(trimmed) < len(buf) {
			buf = trimmed
			nextOffset = start + int64(len(buf))
		}
	}

	return &RunLogChunk{
		Content:    string(buf),
		Offset:     start,
		NextOffset: nextOffset,
		TotalBytes: total,
		Truncated:  start > 0,
		HasMore:    nextOffset < total,
		Exists:     true,
	}, nil
}

func trimIncompleteTrailingUTF8(b []byte) []byte {
	n := len(b)
	if n == 0 || utf8.Valid(b[max(0, n-4):]) {
		return b
	}
	// Backtrack up to 3 bytes to drop an incomplete trailing UTF-8 sequence.
	for cut := 1; cut <= 3 && cut <= n; cut++ {
		if utf8.Valid(b[max(0, n-cut-4) : n-cut]) {
			return b[:n-cut]
		}
	}
	return b
}

// SweepOldLogs removes expired or excess per-run log files from logDir.
func SweepOldLogs(logDir string, maxAge time.Duration, maxFiles int) int {
	dir := strings.TrimSpace(logDir)
	if dir == "" {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	type logFile struct {
		path    string
		modTime time.Time
	}
	cutoff := time.Now().Add(-maxAge)
	var kept []logFile
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		if maxAge > 0 && info.ModTime().Before(cutoff) {
			if os.Remove(fullPath) == nil {
				removed++
			}
			continue
		}
		kept = append(kept, logFile{path: fullPath, modTime: info.ModTime()})
	}
	if maxFiles > 0 && len(kept) > maxFiles {
		sort.Slice(kept, func(i, j int) bool {
			return kept[i].modTime.Before(kept[j].modTime)
		})
		excess := len(kept) - maxFiles
		for i := 0; i < excess; i++ {
			if os.Remove(kept[i].path) == nil {
				removed++
			}
		}
	}
	return removed
}
