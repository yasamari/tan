package importer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/settings"
)

const (
	GalleryDLArchiveTable = "gallery_dl_archive"
	defaultImageFilter    = "extension in ('jpg', 'jpeg', 'png', 'webp', 'gif', 'avif', 'bmp')"
	maxCapturedOutput     = 16 * 1024
	defaultIdleTimeout    = 30 * time.Minute
)

// ErrImportStalled is returned when gallery-dl produces no stdout or stderr output for longer
// than the idle watchdog threshold (30 minutes by default, safely above typical 15-minute 429 waits).
var ErrImportStalled = errors.New("gallery-dl stalled without output")

// blockedExtraOptionKeys prevents user-supplied extra_options from overriding security-sensitive,
// filesystem, execution, proxy, or archive settings on any gallery-dl extractor.
var blockedExtraOptionKeys = map[string]struct{}{
	"archive":          {},
	"archive-event":    {},
	"archive-format":   {},
	"archive-pragma":   {},
	"archive-prefix":   {},
	"archive-table":    {},
	"base-directory":   {},
	"browser":          {},
	"cache":            {},
	"config":           {},
	"cookies":          {},
	"cookies-update":   {},
	"directory":        {},
	"exec":             {},
	"filename":         {},
	"parent-directory": {},
	"parent-metadata":  {},
	"path-remove":      {},
	"path-replace":     {},
	"path-restrict":    {},
	"postprocessors":   {},
	"proxy":            {},
	"skip":             {},
	"verify":           {},
}

func isValidOptionKey(k string) bool {
	if len(k) == 0 || len(k) > 64 {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLower && !isDigit {
			return false
		}
		if !isLower && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func isSafeExtraOptionValue(v any) bool {
	switch val := v.(type) {
	case bool, string, float64, int, int64:
		return true
	case []any:
		for _, item := range val {
			if _, ok := item.(string); !ok {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// ResolvedCredential is a decrypted DB-stored credential profile passed into Runner for one execution.
type ResolvedCredential struct {
	Name    string
	Site    string
	Cookie  string
	Options map[string]string
}

// RunOptions configures a single gallery-dl execution.
type RunOptions struct {
	TargetURL       string
	SiteHint        string
	AbortAfterSkips int
	MaxItems        int
	SleepMinSec     *float64
	SleepMaxSec     *float64
	SleepReqMinSec  *float64
	SleepReqMaxSec  *float64
	CookieProfile   string
	Cursor          string
	ForceReimport   bool
	ExtraOptions    json.RawMessage
	Credentials     []ResolvedCredential
	Settings        settings.ImporterSettings
	LogWriter       *RunLogWriter
}

// DownloadedFile pairs a downloaded image file with its optional sidecar metadata JSON.
type DownloadedFile struct {
	ImagePath    string
	MetadataPath string
}

// RunOutput holds the artifacts and counters produced by a gallery-dl invocation.
type RunOutput struct {
	Files        []DownloadedFile
	SkippedCount int
	AbortedEarly bool
	ResumeCursor string
	ExitCode     int
	Stderr       string
	cleanupDir   string
}

// Cleanup removes the temporary staging directory created for this run.
func (o *RunOutput) Cleanup() {
	if o != nil && o.cleanupDir != "" {
		_ = os.RemoveAll(o.cleanupDir)
		o.cleanupDir = ""
	}
}

// Runner invokes gallery-dl inside an isolated temp directory with a PostgreSQL archive backend.
type Runner struct {
	dbCfg       config.DBConfig
	importCfg   config.ImportConfig
	workRoot    string
	logDir      string
	idleTimeout time.Duration
	logger      *slog.Logger
}

// NewRunner constructs a Runner.
func NewRunner(dbCfg config.DBConfig, importCfg config.ImportConfig, logger *slog.Logger) *Runner {
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		dbCfg:     dbCfg,
		importCfg: importCfg,
		logger:    logger,
	}
}

// SetWorkRoot sets a dedicated parent directory (e.g. under local storage) for ephemeral gallery-dl
// download workspaces instead of the system /tmp directory.
func (r *Runner) SetWorkRoot(dir string) {
	r.workRoot = strings.TrimSpace(dir)
}

// SetLogDir configures the directory where per-run gallery-dl log files are written.
func (r *Runner) SetLogDir(dir string) {
	r.logDir = strings.TrimSpace(dir)
}

// OpenRunLog opens a per-run gallery-dl log writer when a log directory is configured.
// Returns (nil, nil) if log storage is not configured.
func (r *Runner) OpenRunLog(runID uuid.UUID) (*RunLogWriter, error) {
	if r.logDir == "" || runID == uuid.Nil {
		return nil, nil
	}
	return OpenRunLog(r.logDir, runID)
}

// SweepOldLogs removes expired or excess per-run gallery-dl log files.
func (r *Runner) SweepOldLogs() {
	if r.logDir == "" {
		return
	}
	if removed := SweepOldLogs(r.logDir, defaultLogMaxAge, defaultLogMaxFiles); removed > 0 {
		r.logger.Info("swept old gallery-dl log files", "count", removed, "dir", r.logDir)
	}
}

// SweepStaleTempDirs removes leftover gdl-* download workspaces from prior interrupted/crashed runs.
func (r *Runner) SweepStaleTempDirs() {
	if r.workRoot == "" {
		return
	}
	entries, err := os.ReadDir(r.workRoot)
	if err != nil {
		return
	}
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "gdl-") {
			continue
		}
		fullPath := filepath.Join(r.workRoot, entry.Name())
		if err := os.RemoveAll(fullPath); err != nil {
			r.logger.Warn("failed to remove stale gallery-dl temp dir", "path", fullPath, "error", err)
			continue
		}
		removed++
	}
	if removed > 0 {
		r.logger.Info("swept stale gallery-dl temp directories", "count", removed, "root", r.workRoot)
	}
}

// BuildConfig creates the ephemeral gallery-dl JSON configuration document for a single run.
// When a matching DB-stored cookie credential is selected, its Netscape cookie text is returned
// so RunStreaming can write it into an ephemeral 0600 file inside the run's private workspace.
func (r *Runner) BuildConfig(opts RunOptions, downloadDir, archiveURI, cookieFilePath string) (map[string]any, string, error) {
	imp := opts.Settings.Normalize()
	site := strings.ToLower(strings.TrimSpace(opts.SiteHint))
	siteCfg := imp.SiteConfigs[site]

	sleepMin := imp.DefaultSleepMinSec
	sleepMax := imp.DefaultSleepMaxSec
	if siteCfg.SleepMinSec != nil {
		sleepMin = *siteCfg.SleepMinSec
	}
	if siteCfg.SleepMaxSec != nil {
		sleepMax = *siteCfg.SleepMaxSec
	}
	if opts.SleepMinSec != nil {
		sleepMin = *opts.SleepMinSec
	}
	if opts.SleepMaxSec != nil {
		sleepMax = *opts.SleepMaxSec
	}
	if sleepMax < sleepMin {
		sleepMax = sleepMin
	}

	reqMin := imp.DefaultSleepRequestMinSec
	reqMax := imp.DefaultSleepRequestMaxSec
	if siteCfg.SleepRequestMinSec != nil {
		reqMin = *siteCfg.SleepRequestMinSec
	}
	if siteCfg.SleepRequestMaxSec != nil {
		reqMax = *siteCfg.SleepRequestMaxSec
	}
	if opts.SleepReqMinSec != nil {
		reqMin = *opts.SleepReqMinSec
	}
	if opts.SleepReqMaxSec != nil {
		reqMax = *opts.SleepReqMaxSec
	}
	if reqMax < reqMin {
		reqMax = reqMin
	}

	postprocessors := make([]map[string]any, 0, 2)
	useArchive := !opts.ForceReimport && archiveURI != ""
	if useArchive {
		// Copy gallery-dl's computed _archive_key into the sidecar JSON before writing metadata so
		// Go can commit the archive entry atomically inside the same PostgreSQL transaction as IngestImported.
		postprocessors = append(postprocessors, map[string]any{
			"name":  "metadata",
			"mode":  "modify",
			"event": "file",
			"fields": map[string]string{
				"tan_archive_key": "{_archive_key}",
			},
		})
	}
	postprocessors = append(postprocessors, map[string]any{
		"name":      "metadata",
		"mode":      "json",
		"extension": "json",
	})

	extractor := map[string]any{
		"base-directory": downloadDir,
		"directory":      []string{"{category}"},
		"filename":       "{num:>04}_{filename}.{extension}",
		"image-filter":   defaultImageFilter,
		"cookies-update": false,
		"sleep":          []float64{sleepMin, sleepMax},
		"sleep-request":  []float64{reqMin, reqMax},
		"postprocessors": postprocessors,
	}

	if useArchive {
		extractor["archive"] = archiveURI
		extractor["archive-table"] = GalleryDLArchiveTable
		extractor["archive-prefix"] = "{category}:"
		// Read-only archive checks in gallery-dl: prevents premature commits when downstream
		// ingestion fails or crashes; Go persists each entry atomically on successful ingest.
		extractor["archive-event"] = []string{}
	}

	if opts.AbortAfterSkips > 0 {
		extractor["skip"] = fmt.Sprintf("abort:%d", opts.AbortAfterSkips)
	} else {
		extractor["skip"] = true
	}

	if opts.MaxItems > 0 {
		extractor["image-range"] = fmt.Sprintf("1-%d", opts.MaxItems)
	}

	if cursor := strings.TrimSpace(opts.Cursor); cursor != "" {
		extractor["cursor"] = cursor
	}

	credByName := make(map[string]ResolvedCredential, len(opts.Credentials))
	var siteCookieCred *ResolvedCredential
	for i := range opts.Credentials {
		c := opts.Credentials[i]
		credByName[c.Name] = c
		if site != "" && strings.EqualFold(c.Site, site) && strings.TrimSpace(c.Cookie) != "" {
			if siteCookieCred == nil || strings.EqualFold(c.Name, site) {
				copyCred := c
				siteCookieCred = &copyCred
			}
		}
	}

	selectedProfile := strings.TrimSpace(opts.CookieProfile)
	if selectedProfile == "" {
		selectedProfile = strings.TrimSpace(siteCfg.DefaultCookieProfile)
	}
	var selectedCookieText string
	if selectedProfile != "" {
		c, ok := credByName[selectedProfile]
		if !ok {
			if opts.CookieProfile != "" {
				return nil, "", fmt.Errorf("credential profile %q is not configured", selectedProfile)
			}
		} else if strings.TrimSpace(c.Cookie) != "" {
			selectedCookieText = c.Cookie
		}
	} else if siteCookieCred != nil {
		selectedCookieText = siteCookieCred.Cookie
	}
	if selectedCookieText != "" && cookieFilePath != "" {
		extractor["cookies"] = cookieFilePath
	}

	// 1. Apply user/source-level extra_options first with strict safety filtering (site-agnostic).
	if len(opts.ExtraOptions) > 0 && site != "" && site != "generic" && isValidOptionKey(site) {
		var parsed map[string]any
		if err := json.Unmarshal(opts.ExtraOptions, &parsed); err == nil && len(parsed) > 0 {
			siteMap, _ := extractor[site].(map[string]any)
			if siteMap == nil {
				siteMap = make(map[string]any)
			}
			for k, v := range parsed {
				key := strings.ToLower(strings.TrimSpace(k))
				if !isValidOptionKey(key) {
					continue
				}
				if _, blocked := blockedExtraOptionKeys[key]; blocked {
					continue
				}
				if !isSafeExtraOptionValue(v) {
					continue
				}
				siteMap[key] = v
			}
			if len(siteMap) > 0 {
				extractor[site] = siteMap
			}
		}
	}

	// 2. Overlay decrypted DB-stored extractor options (selected profile applied last so it takes precedence).
	applyCredOptions := func(c ResolvedCredential) {
		extName := strings.ToLower(strings.TrimSpace(c.Site))
		if extName == "" || len(c.Options) == 0 {
			return
		}
		siteMap, _ := extractor[extName].(map[string]any)
		if siteMap == nil {
			siteMap = make(map[string]any, len(c.Options))
		}
		for k, v := range c.Options {
			if strings.TrimSpace(k) != "" && v != "" {
				siteMap[k] = v
			}
		}
		if len(siteMap) > 0 {
			extractor[extName] = siteMap
		}
	}
	for _, c := range opts.Credentials {
		if selectedProfile != "" && c.Name == selectedProfile {
			continue
		}
		applyCredOptions(c)
	}
	if selectedProfile != "" {
		if c, ok := credByName[selectedProfile]; ok {
			applyCredOptions(c)
		}
	}

	return map[string]any{
		"extractor": extractor,
		"output": map[string]any{
			"progress": false,
			"mode":     "pipe",
		},
	}, selectedCookieText, nil
}

// Run executes gallery-dl and returns all downloaded (image, sidecar JSON) pairs.
// Callers must invoke out.Cleanup() when finished ingesting the files.
func (r *Runner) Run(ctx context.Context, opts RunOptions) (*RunOutput, error) {
	return r.RunStreaming(ctx, opts, nil)
}

// RunStreaming executes gallery-dl and, when onFile is non-nil, streams each downloaded file
// (with its finalized sidecar JSON) to onFile as soon as gallery-dl prints it to stdout,
// removing each temporary file immediately after ingestion so disk usage stays O(1).
// Callers must still invoke out.Cleanup() to remove the temporary workspace directory.
func (r *Runner) RunStreaming(ctx context.Context, opts RunOptions, onFile func(DownloadedFile)) (*RunOutput, error) {
	if strings.TrimSpace(opts.TargetURL) == "" {
		return nil, errors.New("target url must not be empty")
	}

	var archiveURI string
	if !opts.ForceReimport {
		var err error
		archiveURI, err = r.dbCfg.PostgresURI()
		if err != nil {
			return nil, fmt.Errorf("build postgres archive uri: %w", err)
		}
	}

	workParent := r.workRoot
	if workParent != "" {
		if err := os.MkdirAll(workParent, 0o700); err != nil {
			return nil, fmt.Errorf("create import work root: %w", err)
		}
	}
	tmpDir, err := os.MkdirTemp(workParent, "gdl-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	downloadDir := filepath.Join(tmpDir, "downloads")
	if err := os.MkdirAll(downloadDir, 0o700); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("create download dir: %w", err)
	}

	cookieFilePath := filepath.Join(tmpDir, ".cookies.txt")
	cfgDoc, cookieText, err := r.BuildConfig(opts, downloadDir, archiveURI, cookieFilePath)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	if cookieText != "" {
		if err := os.WriteFile(cookieFilePath, []byte(cookieText), 0o600); err != nil {
			_ = os.RemoveAll(tmpDir)
			return nil, fmt.Errorf("write ephemeral cookie file: %w", err)
		}
	}
	cfgBytes, err := json.Marshal(cfgDoc)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("marshal gallery-dl config: %w", err)
	}

	// Pass ephemeral JSON config (which may contain DB credentials and extractor credentials)
	// via an in-memory pipe on fd 3 (/dev/fd/3) so secrets are never written to disk.
	cfgRead, cfgWrite, err := os.Pipe()
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("create config pipe: %w", err)
	}

	bin := strings.TrimSpace(r.importCfg.GalleryDLBin)
	if bin == "" {
		bin = "gallery-dl"
	}

	watchCtx, cancelWatch := context.WithCancelCause(ctx)
	defer cancelWatch(nil)

	activityCh := make(chan struct{}, 1)
	signalActivity := func() {
		select {
		case activityCh <- struct{}{}:
		default:
		}
	}

	idleTimeout := r.idleTimeout
	if idleTimeout == 0 {
		idleTimeout = defaultIdleTimeout
	}
	if idleTimeout > 0 {
		go func() {
			timer := time.NewTimer(idleTimeout)
			defer timer.Stop()
			for {
				select {
				case <-watchCtx.Done():
					return
				case <-activityCh:
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(idleTimeout)
				case <-timer.C:
					cancelWatch(ErrImportStalled)
					return
				}
			}
		}()
	}

	cmd := exec.CommandContext(watchCtx, bin, "--no-input", "-c", "/dev/fd/3", "--", opts.TargetURL)
	cmd.Dir = tmpDir
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1")
	cmd.ExtraFiles = []*os.File{cfgRead}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			// Send SIGINT so Python raises KeyboardInterrupt and gallery-dl runs its finally
			// block to emit the resume cursor (`Use '-o cursor=...'`) before exiting.
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
		}
		return nil
	}
	cmd.WaitDelay = 10 * time.Second

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = cfgRead.Close()
		_ = cfgWrite.Close()
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	var (
		cursorMu     sync.Mutex
		resumeCursor string
	)
	captureCursor := func(line string) {
		if c := extractResumeCursor(line); c != "" {
			cursorMu.Lock()
			resumeCursor = c
			cursorMu.Unlock()
		}
	}
	var stderrBuf tailBuffer
	stderrBuf.limit = maxCapturedOutput
	stderrBuf.onWrite = signalActivity
	stderrBuf.onLine = func(line string) {
		captureCursor(line)
		opts.LogWriter.WriteLine("stderr", line)
	}
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		_ = cfgRead.Close()
		_ = cfgWrite.Close()
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("start gallery-dl (%s): %w", bin, err)
	}
	_ = cfgRead.Close()
	go func() {
		_, _ = cfgWrite.Write(cfgBytes)
		_ = cfgWrite.Close()
	}()

	downloadPrefix := filepath.Clean(downloadDir) + string(filepath.Separator)
	streamed := make(map[string]struct{})
	skippedCount := 0
	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		signalActivity()
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		captureCursor(line)
		opts.LogWriter.WriteLine("stdout", line)
		// gallery-dl prefixes skipped/archived files with "# " in pipe output mode.
		if strings.HasPrefix(line, "# ") {
			skippedCount++
			continue
		}
		if onFile == nil {
			continue
		}
		cand := line
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(tmpDir, cand)
		}
		cand = filepath.Clean(cand)
		if !strings.HasPrefix(cand, downloadPrefix) || strings.HasSuffix(strings.ToLower(cand), ".json") {
			continue
		}
		if _, already := streamed[cand]; already {
			continue
		}
		info, statErr := os.Stat(cand)
		if statErr != nil || info.IsDir() {
			continue
		}
		metaPath := cand + ".json"
		if _, metaErr := os.Stat(metaPath); metaErr != nil {
			metaPath = ""
		}
		streamed[cand] = struct{}{}
		onFile(DownloadedFile{
			ImagePath:    cand,
			MetadataPath: metaPath,
		})
		_ = os.Remove(cand)
		if metaPath != "" {
			_ = os.Remove(metaPath)
		}
	}

	waitErr := cmd.Wait()
	stderrBuf.FlushLine()
	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
	}

	remaining, scanErr := ScanDownloadedFiles(downloadDir)
	if scanErr != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("scan downloaded files: %w", scanErr)
	}
	var files []DownloadedFile
	if onFile != nil {
		for _, f := range remaining {
			cleanPath := filepath.Clean(f.ImagePath)
			if _, already := streamed[cleanPath]; already {
				continue
			}
			streamed[cleanPath] = struct{}{}
			onFile(f)
			_ = os.Remove(f.ImagePath)
			if f.MetadataPath != "" {
				_ = os.Remove(f.MetadataPath)
			}
		}
	} else {
		files = remaining
	}

	abortedEarly := opts.AbortAfterSkips > 0 && skippedCount >= opts.AbortAfterSkips
	cursorMu.Lock()
	finalCursor := resumeCursor
	cursorMu.Unlock()
	out := &RunOutput{
		Files:        files,
		SkippedCount: skippedCount,
		AbortedEarly: abortedEarly,
		ResumeCursor: finalCursor,
		ExitCode:     exitCode,
		Stderr:       RedactLogLine(strings.TrimSpace(stderrBuf.String())),
		cleanupDir:   tmpDir,
	}

	if waitErr != nil {
		if errors.Is(context.Cause(watchCtx), ErrImportStalled) {
			return out, fmt.Errorf("%w (no output for %s)", ErrImportStalled, idleTimeout)
		}
		// Return out alongside the error so callers can still inspect counters/remaining files.
		if out.Stderr != "" {
			return out, fmt.Errorf("gallery-dl exited with code %d: %s", exitCode, out.Stderr)
		}
		return out, fmt.Errorf("gallery-dl failed: %w", waitErr)
	}
	return out, nil
}

// ScanDownloadedFiles walks downloadDir and pairs each non-JSON downloaded file with its sidecar "<file>.json".
func ScanDownloadedFiles(downloadDir string) ([]DownloadedFile, error) {
	var imagePaths []string
	err := filepath.WalkDir(downloadDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
			return nil
		}
		imagePaths = append(imagePaths, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(imagePaths)

	out := make([]DownloadedFile, 0, len(imagePaths))
	for _, imgPath := range imagePaths {
		metaPath := imgPath + ".json"
		if _, err := os.Stat(metaPath); err != nil {
			metaPath = ""
		}
		out = append(out, DownloadedFile{
			ImagePath:    imgPath,
			MetadataPath: metaPath,
		})
	}
	return out, nil
}

// tailBuffer retains the last `limit` bytes written (ring-like tail) and forwards each
// complete newline-delimited line to onLine for live log streaming.
type tailBuffer struct {
	buf     []byte
	limit   int
	lineBuf bytes.Buffer
	onWrite func()
	onLine  func(string)
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	if b.onWrite != nil && len(p) > 0 {
		b.onWrite()
	}
	if b.limit > 0 && len(p) > 0 {
		if len(p) >= b.limit {
			b.buf = append(b.buf[:0], p[len(p)-b.limit:]...)
		} else {
			if overflow := len(b.buf) + len(p) - b.limit; overflow > 0 {
				copy(b.buf, b.buf[overflow:])
				b.buf = b.buf[:len(b.buf)-overflow]
			}
			b.buf = append(b.buf, p...)
		}
	}
	if b.onLine != nil && len(p) > 0 {
		rem := p
		for len(rem) > 0 {
			idx := bytes.IndexByte(rem, '\n')
			if idx < 0 {
				b.lineBuf.Write(rem)
				break
			}
			b.lineBuf.Write(rem[:idx])
			b.onLine(b.lineBuf.String())
			b.lineBuf.Reset()
			rem = rem[idx+1:]
		}
	}
	return len(p), nil
}

func (b *tailBuffer) FlushLine() {
	if b.onLine != nil && b.lineBuf.Len() > 0 {
		b.onLine(b.lineBuf.String())
		b.lineBuf.Reset()
	}
}

func (b *tailBuffer) String() string {
	return string(b.buf)
}

var _ io.Writer = (*tailBuffer)(nil)

var resumeCursorRe = regexp.MustCompile(`Use\s+['"]-o\s+cursor=([^'"]+)['"]`)

// extractResumeCursor parses gallery-dl's resume hint line, e.g.:
// `[twitter][info] Use '-o cursor=123456' to continue downloading from the current position`
func extractResumeCursor(line string) string {
	if m := resumeCursorRe.FindStringSubmatch(line); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}
