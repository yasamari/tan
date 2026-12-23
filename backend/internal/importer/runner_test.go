package importer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/settings"
)

func TestBuildConfigPostgresArchiveAbortAndCookies(t *testing.T) {
	r := NewRunner(
		config.DBConfig{Socket: "/run/postgresql", Port: 5432, User: "tan", Name: "tan"},
		config.ImportConfig{},
		nil,
	)

	archiveURI, err := r.dbCfg.PostgresURI()
	if err != nil {
		t.Fatalf("PostgresURI failed: %v", err)
	}

	cookiePath := "/tmp/dl/.cookies.txt"
	cfg, cookieText, err := r.BuildConfig(RunOptions{
		TargetURL:       "https://example.com/bookmarks",
		SiteHint:        "site-a",
		AbortAfterSkips: 5,
		MaxItems:        50,
		CookieProfile:   "site-a",
		ExtraOptions:    json.RawMessage(`{"include": "media", "retweets": false, "exec": "rm -rf /", "api-key": "hijack-attempt", "nested": {"bad": true}}`),
		Credentials: []ResolvedCredential{
			{
				Name:    "site-a",
				Site:    "site-a",
				Cookie:  "# Netscape HTTP Cookie File\n.example.com\tTRUE\t/\tTRUE\t0\tsid\tval\n",
				Options: map[string]string{"api-key": "db-secret"},
			},
			{
				Name:    "site-b",
				Site:    "site-b",
				Options: map[string]string{"refresh-token": "secret-from-db"},
			},
		},
		Settings: settings.DefaultImporterSettings(),
	}, "/tmp/dl", archiveURI, cookiePath)
	if err != nil {
		t.Fatalf("BuildConfig failed: %v", err)
	}

	ext := cfg["extractor"].(map[string]any)
	if ext["archive"] != archiveURI {
		t.Fatalf("unexpected archive uri: %v", ext["archive"])
	}
	if ext["archive-table"] != GalleryDLArchiveTable {
		t.Fatalf("unexpected archive-table: %v", ext["archive-table"])
	}
	if ext["archive-prefix"] != "{category}:" {
		t.Fatalf("unexpected archive-prefix: %v", ext["archive-prefix"])
	}
	if events, ok := ext["archive-event"].([]string); !ok || len(events) != 0 {
		t.Fatalf("expected empty archive-event for read-only checks, got %#v", ext["archive-event"])
	}
	if ext["skip"] != "abort:5" {
		t.Fatalf("expected abort:5, got %v", ext["skip"])
	}
	if ext["image-range"] != "1-50" {
		t.Fatalf("expected 1-50, got %v", ext["image-range"])
	}
	if ext["cookies"] != cookiePath || ext["cookies-update"] != false {
		t.Fatalf("unexpected cookie settings: %v / %v", ext["cookies"], ext["cookies-update"])
	}
	if cookieText == "" {
		t.Fatalf("expected resolved cookie text to be returned")
	}
	siteA := ext["site-a"].(map[string]any)
	if siteA["retweets"] != false || siteA["include"] != "media" {
		t.Fatalf("expected safe extra options forwarded, got %#v", siteA)
	}
	if _, exists := siteA["exec"]; exists {
		t.Fatalf("blocked extra option 'exec' should not be forwarded")
	}
	if _, exists := siteA["nested"]; exists {
		t.Fatalf("non-scalar nested extra option should not be forwarded")
	}
	if siteA["api-key"] != "db-secret" {
		t.Fatalf("DB credential must not be overwritten by user extra_options, got %v", siteA["api-key"])
	}
	siteB := ext["site-b"].(map[string]any)
	if siteB["refresh-token"] != "secret-from-db" {
		t.Fatalf("expected DB-loaded extractor credential, got %v", siteB["refresh-token"])
	}
	outCfg := cfg["output"].(map[string]any)
	if outCfg["mode"] != "pipe" {
		t.Fatalf("expected output.mode=pipe, got %v", outCfg["mode"])
	}
	pps := ext["postprocessors"].([]map[string]any)
	if len(pps) != 2 || pps[0]["mode"] != "modify" || pps[1]["mode"] != "json" {
		t.Fatalf("expected modify+json postprocessors when archive enabled, got %#v", pps)
	}
	if _, hasDir := pps[1]["directory"]; hasDir {
		t.Fatalf("metadata postprocessor should omit directory so sidecar json is written beside image")
	}
}

func TestBuildConfigRejectsUnknownCookieProfile(t *testing.T) {
	r := NewRunner(config.DBConfig{}, config.ImportConfig{}, nil)
	_, _, err := r.BuildConfig(RunOptions{
		TargetURL:     "https://x.com/i/bookmarks",
		CookieProfile: "../../etc/passwd",
		Settings:      settings.DefaultImporterSettings(),
	}, "/tmp/dl", "", "")
	if err == nil {
		t.Fatal("expected error for unknown cookie profile")
	}
}

func TestCredentialCipherRoundTrip(t *testing.T) {
	cipher, err := NewCredentialCipher("test-secret-key", "")
	if err != nil {
		t.Fatalf("NewCredentialCipher failed: %v", err)
	}
	in := CredentialSecretPayload{
		Cookie:  "# Netscape\n.example.com\tTRUE\t/\tTRUE\t0\ta\tb\n",
		Options: map[string]string{"refresh-token": "tok-123"},
	}
	blob, err := cipher.Encrypt(in)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	out, err := cipher.Decrypt(blob)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if out.Cookie != in.Cookie || out.Options["refresh-token"] != "tok-123" {
		t.Fatalf("unexpected decrypted payload: %#v", out)
	}

	otherCipher, err := NewCredentialCipher("different-key", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherCipher.Decrypt(blob); err == nil {
		t.Fatal("expected decryption failure with wrong key")
	}
}

func TestScanDownloadedFiles(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pixiv")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	img1 := filepath.Join(sub, "0001_a.png")
	if err := os.WriteFile(img1, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img1+".json", []byte(`{"category":"pixiv"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	files, err := ScanDownloadedFiles(dir)
	if err != nil {
		t.Fatalf("ScanDownloadedFiles failed: %v", err)
	}
	if len(files) != 1 || files[0].ImagePath != img1 || files[0].MetadataPath != img1+".json" {
		t.Fatalf("unexpected scan result: %+v", files)
	}
}

func TestSweepStaleTempDirsRemovesOnlyGDLPrefix(t *testing.T) {
	root := t.TempDir()
	stale := filepath.Join(root, "gdl-12345")
	keep := filepath.Join(root, "other-dir")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(keep, 0o700); err != nil {
		t.Fatal(err)
	}

	r := NewRunner(config.DBConfig{}, config.ImportConfig{}, nil)
	r.SetWorkRoot(root)
	r.SweepStaleTempDirs()

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("expected stale gdl-* dir to be removed")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("expected unrelated dir to remain: %v", err)
	}
}

func TestExtractResumeCursor(t *testing.T) {
	tests := []struct {
		line string
		want string
	}{
		{
			line: "[twitter][info] Use '-o cursor=1234567890_abc' to continue downloading from the current position",
			want: "1234567890_abc",
		},
		{
			line: `[pixiv][info] Use "-o cursor=offset:60" to continue downloading`,
			want: "offset:60",
		},
		{
			line: "downloads/twitter/0001_image.jpg",
			want: "",
		},
	}
	for _, tc := range tests {
		if got := extractResumeCursor(tc.line); got != tc.want {
			t.Fatalf("extractResumeCursor(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestBuildConfigSetsCursorWhenProvided(t *testing.T) {
	r := NewRunner(config.DBConfig{}, config.ImportConfig{}, nil)
	doc, _, err := r.BuildConfig(RunOptions{
		TargetURL: "https://x.com/i/bookmarks",
		SiteHint:  "twitter",
		Cursor:    "DAAHCgABG_test_cursor",
		Settings:  settings.DefaultImporterSettings(),
	}, "/tmp/dl", "postgresql://u:p@localhost/tan", "")
	if err != nil {
		t.Fatalf("BuildConfig failed: %v", err)
	}
	ext := doc["extractor"].(map[string]any)
	if ext["cursor"] != "DAAHCgABG_test_cursor" {
		t.Fatalf("expected extractor.cursor to be set, got %v", ext["cursor"])
	}
}
