package tagindex

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	// Magic is the 4-byte file header magic for danbooru-tag-index bundles.
	Magic = "DBIX"
	// SupportedVersion is the binary bundle format version supported by this parser.
	SupportedVersion uint16 = 4

	headerSize = 64
	recordSize = 24
	aliasCode  = 255
)

// LangCodes maps DBIX v4 language slot indices to canonical language codes.
var LangCodes = [5]string{"zh_hans", "zh_hant", "ja", "en", "ko"}

// ErrUnsupportedVersion is returned when the bundle header version differs from SupportedVersion.
var ErrUnsupportedVersion = errors.New("unsupported tag index bundle version")

// Header holds the parsed 64-byte DBIX v4 bundle header.
type Header struct {
	Version       uint16
	NumTags       uint32
	NumMonths     uint16
	NumCategories uint8
	TotalsOff     uint32
	CategoriesOff uint32
	TableOff      uint32
	NamesOff      uint32
	I18nOff       uint32
	SearchOff     uint32
	SearchLen     uint32
	ValuesOff     uint32
	EpochMonth    uint16
	FirstComplete uint16
	LastComplete  uint16
	BuiltDate     uint32 // YYYYMMDD
}

// Translation represents a display-safe translation entry for a tag in a specific language.
type Translation struct {
	TagName string
	Lang    string
	Label   string
}

// SearchAlias represents all lowercased search terms (including script variants) for a single tag.
type SearchAlias struct {
	TagName string
	Terms   []string
}

// ParsedBundle contains the metadata, translations, and search aliases extracted from a DBIX v4 bundle.
type ParsedBundle struct {
	Header       Header
	TagNames     map[string]struct{}
	Translations []Translation
	Aliases      []SearchAlias
}

// ParseHeader decodes and validates the 64-byte DBIX v4 header.
func ParseHeader(data []byte) (Header, error) {
	if len(data) < headerSize {
		return Header{}, fmt.Errorf("bundle too short for header: %d bytes", len(data))
	}
	if string(data[0:4]) != Magic {
		return Header{}, fmt.Errorf("invalid bundle magic %q (expected %q)", string(data[0:4]), Magic)
	}
	h := Header{
		Version:       binary.LittleEndian.Uint16(data[4:6]),
		NumTags:       binary.LittleEndian.Uint32(data[6:10]),
		NumMonths:     binary.LittleEndian.Uint16(data[10:12]),
		NumCategories: data[12],
		TotalsOff:     binary.LittleEndian.Uint32(data[16:20]),
		CategoriesOff: binary.LittleEndian.Uint32(data[20:24]),
		TableOff:      binary.LittleEndian.Uint32(data[24:28]),
		NamesOff:      binary.LittleEndian.Uint32(data[28:32]),
		I18nOff:       binary.LittleEndian.Uint32(data[32:36]),
		SearchOff:     binary.LittleEndian.Uint32(data[36:40]),
		SearchLen:     binary.LittleEndian.Uint32(data[40:44]),
		ValuesOff:     binary.LittleEndian.Uint32(data[44:48]),
		EpochMonth:    binary.LittleEndian.Uint16(data[48:50]),
		FirstComplete: binary.LittleEndian.Uint16(data[50:52]),
		LastComplete:  binary.LittleEndian.Uint16(data[52:54]),
		BuiltDate:     binary.LittleEndian.Uint32(data[54:58]),
	}
	if h.Version != SupportedVersion {
		return Header{}, fmt.Errorf("%w: got %d, want %d", ErrUnsupportedVersion, h.Version, SupportedVersion)
	}
	return h, nil
}

// Parse parses a complete DBIX v4 bundle byte slice into display translations and search aliases.
func Parse(data []byte) (*ParsedBundle, error) {
	h, err := ParseHeader(data)
	if err != nil {
		return nil, err
	}

	totalLen := uint64(len(data))
	tableEnd := uint64(h.TableOff) + uint64(h.NumTags)*recordSize
	searchEnd := uint64(h.SearchOff) + uint64(h.SearchLen)
	for name, off := range map[string]uint64{
		"table":      uint64(h.TableOff),
		"table_end":  tableEnd,
		"names":      uint64(h.NamesOff),
		"i18n":       uint64(h.I18nOff),
		"search":     uint64(h.SearchOff),
		"search_end": searchEnd,
		"values":     uint64(h.ValuesOff),
	} {
		if off > totalLen {
			return nil, fmt.Errorf("bundle section %s offset %d exceeds data length %d", name, off, totalLen)
		}
	}
	if h.TableOff < headerSize {
		return nil, fmt.Errorf("bundle table offset %d overlaps header", h.TableOff)
	}

	namesSec := data[h.NamesOff:h.I18nOff]
	i18nSec := data[h.I18nOff:h.SearchOff]
	searchSec := data[h.SearchOff:searchEnd]

	if h.NamesOff > h.I18nOff || h.I18nOff > h.SearchOff {
		return nil, errors.New("bundle section offsets are out of order")
	}

	searchRows := splitSearchRows(searchSec)
	if len(searchRows) != int(h.NumTags) {
		return nil, fmt.Errorf("search row count mismatch: got %d rows for %d tags", len(searchRows), h.NumTags)
	}

	tagNames := make(map[string]struct{}, int(h.NumTags))
	translations := make([]Translation, 0, int(h.NumTags))
	aliases := make([]SearchAlias, 0, int(h.NumTags))

	for i := range int(h.NumTags) {
		recOff := int(h.TableOff) + i*recordSize
		rec := data[recOff : recOff+recordSize]

		nameOff := uint64(binary.LittleEndian.Uint32(rec[0:4]))
		nameLen := uint64(rec[4])
		if nameOff+nameLen > uint64(len(namesSec)) {
			return nil, fmt.Errorf("tag %d name slice [%d:%d] out of bounds", i, nameOff, nameOff+nameLen)
		}
		tagName := strings.TrimSpace(string(namesSec[nameOff : nameOff+nameLen]))
		if tagName == "" {
			continue
		}
		tagLower := strings.ToLower(tagName)
		tagNames[tagLower] = struct{}{}

		i18nRelOff := uint64(binary.LittleEndian.Uint32(rec[19:23]))
		if i18nRelOff > uint64(len(i18nSec)) {
			return nil, fmt.Errorf("tag %d i18n offset %d out of bounds", i, i18nRelOff)
		}

		entries, err := decodeI18nBlock(i18nSec[i18nRelOff:])
		if err != nil {
			return nil, fmt.Errorf("tag %d (%q) i18n decode: %w", i, tagName, err)
		}
		seenLang := make(map[string]struct{}, len(LangCodes))
		for _, e := range entries {
			if e.code == aliasCode || int(e.code) >= len(LangCodes) {
				continue
			}
			lang := LangCodes[e.code]
			if lang != "ja" {
				continue
			}
			if _, dup := seenLang[lang]; dup {
				continue
			}
			label := strings.TrimSpace(e.text)
			if label == "" {
				continue
			}
			seenLang[lang] = struct{}{}
			translations = append(translations, Translation{
				TagName: tagLower,
				Lang:    lang,
				Label:   label,
			})
		}

		rawTerms := bytes.Split(searchRows[i], []byte{0x1f})
		seenTerm := make(map[string]struct{}, len(rawTerms))
		terms := make([]string, 0, len(rawTerms))
		for _, rt := range rawTerms {
			t := strings.TrimSpace(strings.ToLower(string(rt)))
			if t == "" || t == tagLower {
				continue
			}
			if _, dup := seenTerm[t]; dup {
				continue
			}
			seenTerm[t] = struct{}{}
			terms = append(terms, t)
		}
		if len(terms) > 0 {
			aliases = append(aliases, SearchAlias{
				TagName: tagLower,
				Terms:   terms,
			})
		}
	}

	return &ParsedBundle{
		Header:       h,
		TagNames:     tagNames,
		Translations: translations,
		Aliases:      aliases,
	}, nil
}

type i18nEntry struct {
	code byte
	text string
}

func decodeI18nBlock(block []byte) ([]i18nEntry, error) {
	count, n := binary.Uvarint(block)
	if n <= 0 {
		return nil, errors.New("invalid entry count varint")
	}
	pos := uint64(n)
	entries := make([]i18nEntry, 0, count)
	for range count {
		if pos >= uint64(len(block)) {
			return nil, errors.New("truncated entry code")
		}
		code := block[pos]
		pos++

		textLen, m := binary.Uvarint(block[pos:])
		if m <= 0 {
			return nil, errors.New("invalid entry length varint")
		}
		pos += uint64(m)

		if pos+textLen > uint64(len(block)) {
			return nil, errors.New("truncated entry text")
		}
		text := string(block[pos : pos+textLen])
		pos += textLen
		entries = append(entries, i18nEntry{code: code, text: text})
	}
	return entries, nil
}

func splitSearchRows(searchSec []byte) [][]byte {
	if len(searchSec) == 0 {
		return nil
	}
	trimmed := searchSec
	if trimmed[len(trimmed)-1] == '\n' {
		trimmed = trimmed[:len(trimmed)-1]
	}
	if len(trimmed) == 0 {
		return [][]byte{{}}
	}
	return bytes.Split(trimmed, []byte{'\n'})
}
