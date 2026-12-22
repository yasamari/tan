package parser

import "strings"

// GenericParser normalizes gallery-dl metadata JSON for sites without a dedicated parser.
type GenericParser struct{}

func (*GenericParser) Site() string { return "generic" }

func (*GenericParser) Match(string) bool { return true }

func (*GenericParser) Parse(raw map[string]any, rawBytes []byte) (*NormalizedMetadata, error) {
	site := strings.ToLower(strings.TrimSpace(stringField(raw, "category")))
	if site == "" {
		site = "generic"
	}

	sourceURL := stringField(raw, "post_url", "page_url", "source", "url")
	externalID := stringField(raw, "post_id", "id", "gallery_id")
	if externalID == "" {
		externalID = hashFallbackID(site, sourceURL, stringField(raw, "filename"))
	}

	pageIndex := 0
	if num, ok := intField(raw, "num"); ok && num > 0 {
		pageIndex = num - 1
	}
	pageCount, _ := intField(raw, "count", "page_count")

	var author *AuthorMetadata
	var artistKey string
	if sub := mapField(raw, "author", "artist", "user"); sub != nil {
		id := stringField(sub, "id")
		handle := strings.TrimPrefix(stringField(sub, "handle", "username", "account", "name"), "@")
		name := stringField(sub, "nick", "display_name", "name")
		url := stringField(sub, "url")
		if id != "" || handle != "" || name != "" {
			author = &AuthorMetadata{ID: id, Name: name, Handle: handle, URL: url}
		}
		artistKey = handle
		if artistKey == "" {
			artistKey = id
		}
	} else if a := stringField(raw, "artist", "author", "uploader", "username"); a != "" {
		handle := strings.TrimPrefix(a, "@")
		author = &AuthorMetadata{Name: a, Handle: handle}
		artistKey = handle
	}

	filename := stringField(raw, "filename")
	ext := stringField(raw, "extension")
	if filename != "" && ext != "" && !strings.HasSuffix(strings.ToLower(filename), "."+strings.ToLower(ext)) {
		filename = filename + "." + ext
	}

	var tags []MetadataTag
	if artistKey != "" {
		if t := buildPrefixedArtistTag(site, artistKey); t != nil {
			tags = append(tags, *t)
		}
	}

	return &NormalizedMetadata{
		Site:       site,
		ExternalID: externalID,
		PageIndex:  pageIndex,
		PageCount:  pageCount,
		SourceURL:  sourceURL,
		MediaURL:   stringField(raw, "url"),
		Filename:   filename,
		Title:      stringField(raw, "title"),
		Caption:    stripHTML(stringField(raw, "caption", "description", "content")),
		Author:     author,
		PostedAt:   parseTimeField(raw, "date", "created_at"),
		Tags:       tags,
		Raw:        sanitizeRawJSON(rawBytes),
	}, nil
}
