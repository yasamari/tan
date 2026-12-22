package parser

import (
	"strings"
	"testing"

	"github.com/yasamari/tan/backend/internal/db"
)

func TestTwitterParserPrefersAuthorOverUserAndEmitsArtistTagOnly(t *testing.T) {
	raw := []byte(`{
		"category": "twitter",
		"tweet_id": 2134976828456763424,
		"num": 2,
		"count": 4,
		"content": "イラスト描きました #イラスト #fanart",
		"hashtags": ["イラスト", "fanart"],
		"date": "2026-12-01 12:34:56",
		"filename": "abc123",
		"extension": "jpg",
		"url": "https://pbs.twimg.com/media/abc123.jpg",
		"tan_archive_key": "twitter:2134976828456763424_2",
		"user": {"id": 999, "name": "bookmark_owner", "nick": "Me"},
		"author": {"id": 1999999999999999999, "name": "Artist_Handle", "nick": "絵師さん"}
	}`)

	reg := DefaultRegistry()
	meta, err := reg.Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if meta.ArchiveKey != "twitter:2134976828456763424_2" {
		t.Fatalf("expected archive key to be extracted, got %q", meta.ArchiveKey)
	}
	if strings.Contains(string(meta.Raw), "tan_archive_key") {
		t.Fatalf("expected tan_archive_key to be stripped from stored Raw metadata")
	}
	if meta.Site != "twitter" || meta.ExternalID != "2134976828456763424" {
		t.Fatalf("unexpected site/id: %+v", meta)
	}
	if meta.PageIndex != 1 || meta.PageCount != 4 {
		t.Fatalf("expected page 1/4, got %d/%d", meta.PageIndex, meta.PageCount)
	}
	if meta.Author == nil || meta.Author.ID != "1999999999999999999" || meta.Author.Handle != "Artist_Handle" || meta.Author.Name != "絵師さん" {
		t.Fatalf("unexpected author: %+v", meta.Author)
	}
	if meta.SourceURL != "https://x.com/Artist_Handle/status/2134976828456763424" {
		t.Fatalf("unexpected source_url: %s", meta.SourceURL)
	}
	if len(meta.Tags) != 1 || meta.Tags[0].Name != "twitter:artist_handle" || meta.Tags[0].Category != db.TagCategoryArtist {
		t.Fatalf("expected only prefixed artist tag, got: %+v", meta.Tags)
	}
}

func TestPixivParserZeroBasedPageAndStripsHTMLCaption(t *testing.T) {
	raw := []byte(`{
		"category": "pixiv",
		"id": 12345678,
		"num": 0,
		"page_count": 3,
		"title": "夏の空",
		"caption": "こんにちは<br /><strong>テスト</strong> &amp; 作品",
		"tags": ["オリジナル", "青空"],
		"date": "2026-12-02T08:00:00Z",
		"filename": "12345678_p0",
		"extension": "png",
		"user": {"id": 7777, "name": "Pixiv絵師", "account": "pixiv_artist"}
	}`)

	reg := DefaultRegistry()
	meta, err := reg.Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if meta.Site != "pixiv" || meta.ExternalID != "12345678" || meta.PageIndex != 0 || meta.PageCount != 3 {
		t.Fatalf("unexpected pixiv metadata: %+v", meta)
	}
	if meta.Caption != "こんにちは\nテスト & 作品" {
		t.Fatalf("unexpected caption: %q", meta.Caption)
	}
	if len(meta.Tags) != 1 || meta.Tags[0].Name != "pixiv:pixiv_artist" || meta.Tags[0].Category != db.TagCategoryArtist {
		t.Fatalf("expected only prefixed artist tag (no pixiv site tags), got: %+v", meta.Tags)
	}
}

func TestDetectSiteFromURL(t *testing.T) {
	cases := map[string]string{
		"https://x.com/i/bookmarks":                "twitter",
		"https://twitter.com/user/status/123":      "twitter",
		"https://www.pixiv.net/artworks/12345":     "pixiv",
		"https://danbooru.donmai.us/posts/1234567": "generic",
	}
	for u, want := range cases {
		if got := DetectSiteFromURL(u); got != want {
			t.Errorf("DetectSiteFromURL(%q) = %q, want %q", u, got, want)
		}
	}
}
