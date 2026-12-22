package parser

import (
	"fmt"
	"strings"
)

// PixivParser normalizes gallery-dl metadata JSON for Pixiv artworks.
type PixivParser struct{}

func (*PixivParser) Site() string { return "pixiv" }

func (*PixivParser) Match(category string) bool {
	return category == "pixiv"
}

func (*PixivParser) Parse(raw map[string]any, rawBytes []byte) (*NormalizedMetadata, error) {
	illustID := stringField(raw, "id", "illust_id")
	userMap := mapField(raw, "user", "author")

	var author *AuthorMetadata
	var artistKey string
	if userMap != nil {
		userID := stringField(userMap, "id")
		displayName := stringField(userMap, "name")
		account := stringField(userMap, "account")
		var authorURL string
		if userID != "" {
			authorURL = fmt.Sprintf("https://www.pixiv.net/users/%s", userID)
		}
		if userID != "" || displayName != "" || account != "" {
			author = &AuthorMetadata{
				ID:     userID,
				Name:   displayName,
				Handle: account,
				URL:    authorURL,
			}
		}
		artistKey = account
		if artistKey == "" {
			artistKey = userID
		}
	}

	sourceURL := stringField(raw, "post_url")
	if sourceURL == "" && illustID != "" {
		sourceURL = fmt.Sprintf("https://www.pixiv.net/artworks/%s", illustID)
	}
	if illustID == "" {
		illustID = hashFallbackID("pixiv", sourceURL, stringField(raw, "filename"))
	}

	// gallery-dl Pixiv extractor uses 0-based "num" for multi-page artworks.
	pageIndex := 0
	if num, ok := intField(raw, "num"); ok && num >= 0 {
		pageIndex = num
	}
	pageCount, _ := intField(raw, "page_count", "count")

	filename := stringField(raw, "filename")
	ext := stringField(raw, "extension")
	if filename != "" && ext != "" && !strings.HasSuffix(strings.ToLower(filename), "."+strings.ToLower(ext)) {
		filename = filename + "." + ext
	}

	var tags []MetadataTag
	if artistKey != "" {
		if t := buildPrefixedArtistTag("pixiv", artistKey); t != nil {
			tags = append(tags, *t)
		}
	}

	return &NormalizedMetadata{
		Site:       "pixiv",
		ExternalID: illustID,
		PageIndex:  pageIndex,
		PageCount:  pageCount,
		SourceURL:  sourceURL,
		MediaURL:   stringField(raw, "url"),
		Filename:   filename,
		Title:      stringField(raw, "title"),
		Caption:    stripHTML(stringField(raw, "caption")),
		Author:     author,
		PostedAt:   parseTimeField(raw, "date"),
		Tags:       tags,
		Raw:        sanitizeRawJSON(rawBytes),
	}, nil
}
