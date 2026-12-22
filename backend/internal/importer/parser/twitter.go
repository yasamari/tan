package parser

import (
	"fmt"
	"strings"
)

// TwitterParser normalizes gallery-dl metadata JSON for Twitter/X posts.
type TwitterParser struct{}

func (*TwitterParser) Site() string { return "twitter" }

func (*TwitterParser) Match(category string) bool {
	return category == "twitter"
}

func (*TwitterParser) Parse(raw map[string]any, rawBytes []byte) (*NormalizedMetadata, error) {
	tweetID := stringField(raw, "tweet_id", "id")
	// Prefer "author" (original poster) over "user" (which can be the retweeter or bookmark owner).
	authorMap := mapField(raw, "author", "user")

	var author *AuthorMetadata
	var handle string
	if authorMap != nil {
		handle = strings.TrimPrefix(stringField(authorMap, "name", "screen_name"), "@")
		displayName := stringField(authorMap, "nick", "display_name", "name")
		authorID := stringField(authorMap, "id")
		var authorURL string
		if handle != "" {
			authorURL = fmt.Sprintf("https://x.com/%s", handle)
		}
		if authorID != "" || handle != "" || displayName != "" {
			author = &AuthorMetadata{
				ID:     authorID,
				Name:   displayName,
				Handle: handle,
				URL:    authorURL,
			}
		}
	}

	sourceURL := stringField(raw, "post_url")
	if sourceURL == "" && tweetID != "" {
		if handle != "" {
			sourceURL = fmt.Sprintf("https://x.com/%s/status/%s", handle, tweetID)
		} else {
			sourceURL = fmt.Sprintf("https://x.com/i/web/status/%s", tweetID)
		}
	}
	if tweetID == "" {
		tweetID = hashFallbackID("twitter", sourceURL, stringField(raw, "filename"))
	}

	// gallery-dl Twitter extractor uses 1-based "num" for multi-photo tweets.
	pageIndex := 0
	if num, ok := intField(raw, "num"); ok && num > 0 {
		pageIndex = num - 1
	}
	pageCount, _ := intField(raw, "count")

	filename := stringField(raw, "filename")
	ext := stringField(raw, "extension")
	if filename != "" && ext != "" && !strings.HasSuffix(strings.ToLower(filename), "."+strings.ToLower(ext)) {
		filename = filename + "." + ext
	}

	var tags []MetadataTag
	if handle != "" {
		if t := buildPrefixedArtistTag("twitter", handle); t != nil {
			tags = append(tags, *t)
		}
	} else if author != nil && author.ID != "" {
		if t := buildPrefixedArtistTag("twitter", author.ID); t != nil {
			tags = append(tags, *t)
		}
	}

	return &NormalizedMetadata{
		Site:       "twitter",
		ExternalID: tweetID,
		PageIndex:  pageIndex,
		PageCount:  pageCount,
		SourceURL:  sourceURL,
		MediaURL:   stringField(raw, "url"),
		Filename:   filename,
		Caption:    stringField(raw, "content"),
		Author:     author,
		PostedAt:   parseTimeField(raw, "date"),
		Tags:       tags,
		Raw:        sanitizeRawJSON(rawBytes),
	}, nil
}
