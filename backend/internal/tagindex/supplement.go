package tagindex

import (
	"encoding/json"
	"fmt"
	"strings"
)

// DefaultJaSupplementURL is the upstream pictoria Japanese tag translation dictionary.
// It is used to fill missing Japanese labels for non-artist tags present in index_bundle.bin
// (such as general and meta tags, which index_bundle.bin does not ship with `ja` labels).
const DefaultJaSupplementURL = "https://raw.githubusercontent.com/Jannchie/pictoria/main/server/data/tag.ja.json"

// MergeJaSupplement decodes a flat {tag_name: ja_label} JSON object and fills in missing `ja`
// display translations ONLY for tags present in bundle.TagNames (excluding artists and unknown tags).
// Existing `ja` translations from index_bundle.bin are preserved. Newly added labels are also
// appended to SearchAlias terms so PGroonga search finds them.
// Returns the number of supplemental translations added.
func MergeJaSupplement(bundle *ParsedBundle, data []byte) (int, error) {
	if bundle == nil || len(data) == 0 {
		return 0, nil
	}

	var dict map[string]string
	if err := json.Unmarshal(data, &dict); err != nil {
		return 0, fmt.Errorf("decode ja supplement json: %w", err)
	}

	hasJa := make(map[string]struct{}, len(bundle.Translations))
	for _, tr := range bundle.Translations {
		if tr.Lang == "ja" {
			hasJa[tr.TagName] = struct{}{}
		}
	}

	aliasIdx := make(map[string]int, len(bundle.Aliases))
	for i, al := range bundle.Aliases {
		aliasIdx[al.TagName] = i
	}

	added := 0
	for rawName, rawLabel := range dict {
		tagName := strings.TrimSpace(strings.ToLower(rawName))
		if tagName == "" {
			continue
		}
		if _, allowed := bundle.TagNames[tagName]; !allowed {
			continue
		}
		if _, exists := hasJa[tagName]; exists {
			continue
		}
		label := strings.TrimSpace(rawLabel)
		if label == "" || strings.EqualFold(label, tagName) {
			continue
		}

		hasJa[tagName] = struct{}{}
		bundle.Translations = append(bundle.Translations, Translation{
			TagName: tagName,
			Lang:    "ja",
			Label:   label,
		})

		termLower := strings.ToLower(label)
		if idx, ok := aliasIdx[tagName]; ok {
			found := false
			for _, existing := range bundle.Aliases[idx].Terms {
				if existing == termLower {
					found = true
					break
				}
			}
			if !found {
				bundle.Aliases[idx].Terms = append(bundle.Aliases[idx].Terms, termLower)
			}
		} else {
			aliasIdx[tagName] = len(bundle.Aliases)
			bundle.Aliases = append(bundle.Aliases, SearchAlias{
				TagName: tagName,
				Terms:   []string{termLower},
			})
		}

		added++
	}

	return added, nil
}
