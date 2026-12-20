package tagindex

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func buildTestBundle(t *testing.T, version uint16, built uint32) []byte {
	t.Helper()

	type tagFixture struct {
		name     string
		category byte
		i18n     []i18nEntry
		search   string
	}
	tags := []tagFixture{
		{
			name:     "hatsune_miku",
			category: 4,
			i18n: []i18nEntry{
				{code: 0, text: "初音未来"},
				{code: 1, text: "初音未來"},
				{code: 2, text: "初音ミク"},
				{code: 3, text: "Hatsune Miku"},
				{code: 4, text: "하츠네 미쿠"},
				{code: aliasCode, text: "Miku"},
			},
			search: "hatsune_miku\x1f初音未来\x1f初音未來\x1f初音ミク\x1f初音みく\x1fhatsune miku\x1f하츠네 미쿠\x1fmiku\n",
		},
		{
			name:     "1girl",
			category: 0,
			i18n:     nil,
			search:   "1girl\n",
		},
	}

	var names, i18nBuf, searchBuf, table bytes.Buffer
	for _, tf := range tags {
		nameOff := uint32(names.Len())
		nameBytes := []byte(tf.name)
		names.Write(nameBytes)

		i18nOff := uint32(i18nBuf.Len())
		var tmp [binary.MaxVarintLen64]byte
		n := binary.PutUvarint(tmp[:], uint64(len(tf.i18n)))
		i18nBuf.Write(tmp[:n])
		for _, e := range tf.i18n {
			i18nBuf.WriteByte(e.code)
			m := binary.PutUvarint(tmp[:], uint64(len(e.text)))
			i18nBuf.Write(tmp[:m])
			i18nBuf.WriteString(e.text)
		}

		searchBuf.WriteString(tf.search)

		var rec [recordSize]byte
		binary.LittleEndian.PutUint32(rec[0:4], nameOff)
		rec[4] = byte(len(nameBytes))
		rec[5] = tf.category
		binary.LittleEndian.PutUint32(rec[19:23], i18nOff)
		table.Write(rec[:])
	}

	tableOff := uint32(headerSize)
	namesOff := tableOff + uint32(table.Len())
	i18nOff := namesOff + uint32(names.Len())
	searchOff := i18nOff + uint32(i18nBuf.Len())
	searchLen := uint32(searchBuf.Len())
	valuesOff := searchOff + searchLen

	var hdr [headerSize]byte
	copy(hdr[0:4], Magic)
	binary.LittleEndian.PutUint16(hdr[4:6], version)
	binary.LittleEndian.PutUint32(hdr[6:10], uint32(len(tags)))
	binary.LittleEndian.PutUint32(hdr[16:20], tableOff)
	binary.LittleEndian.PutUint32(hdr[20:24], tableOff)
	binary.LittleEndian.PutUint32(hdr[24:28], tableOff)
	binary.LittleEndian.PutUint32(hdr[28:32], namesOff)
	binary.LittleEndian.PutUint32(hdr[32:36], i18nOff)
	binary.LittleEndian.PutUint32(hdr[36:40], searchOff)
	binary.LittleEndian.PutUint32(hdr[40:44], searchLen)
	binary.LittleEndian.PutUint32(hdr[44:48], valuesOff)
	binary.LittleEndian.PutUint32(hdr[54:58], built)

	var out bytes.Buffer
	out.Write(hdr[:])
	out.Write(table.Bytes())
	out.Write(names.Bytes())
	out.Write(i18nBuf.Bytes())
	out.Write(searchBuf.Bytes())
	return out.Bytes()
}

func TestParse_ValidBundle(t *testing.T) {
	raw := buildTestBundle(t, SupportedVersion, 20261220)
	bundle, err := Parse(raw)
	require.NoError(t, err)
	require.Equal(t, uint32(2), bundle.Header.NumTags)
	require.Equal(t, uint32(20261220), bundle.Header.BuiltDate)

	// Only Japanese display translation (code 2) is imported; other languages and aliasCode (255) are excluded.
	require.Len(t, bundle.Translations, 1)
	require.Equal(t, "hatsune_miku", bundle.Translations[0].TagName)
	require.Equal(t, "ja", bundle.Translations[0].Lang)
	require.Equal(t, "初音ミク", bundle.Translations[0].Label)

	// Search aliases include script variants and wiki alias, excluding exact canonical name.
	require.Len(t, bundle.Aliases, 1)
	require.Equal(t, "hatsune_miku", bundle.Aliases[0].TagName)
	require.Contains(t, bundle.Aliases[0].Terms, "初音みく")
	require.Contains(t, bundle.Aliases[0].Terms, "miku")
	require.NotContains(t, bundle.Aliases[0].Terms, "hatsune_miku")
}

func TestParse_UnsupportedVersion(t *testing.T) {
	raw := buildTestBundle(t, 99, 20261220)
	_, err := Parse(raw)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrUnsupportedVersion))
}

func TestParse_InvalidMagic(t *testing.T) {
	raw := buildTestBundle(t, SupportedVersion, 20261220)
	copy(raw[0:4], "NOPE")
	_, err := Parse(raw)
	require.Error(t, err)
}

func TestMergeJaSupplement(t *testing.T) {
	raw := buildTestBundle(t, SupportedVersion, 20261220)
	bundle, err := Parse(raw)
	require.NoError(t, err)

	// hatsune_miku already has ja from bundle (must not be overwritten)
	// 1girl is in bundle without ja (must be filled and added to aliases)
	// some_artist is NOT in bundle (must be excluded)
	supplement := []byte(`{
		"hatsune_miku": "ミク上書きテスト",
		"1girl": "女の子1人",
		"some_artist": "何らかの絵師"
	}`)

	added, err := MergeJaSupplement(bundle, supplement)
	require.NoError(t, err)
	require.Equal(t, 1, added)

	got := make(map[string]string, len(bundle.Translations))
	for _, tr := range bundle.Translations {
		got[tr.TagName] = tr.Label
	}
	require.Equal(t, "初音ミク", got["hatsune_miku"])
	require.Equal(t, "女の子1人", got["1girl"])
	_, hasArtist := got["some_artist"]
	require.False(t, hasArtist)

	aliasMap := make(map[string][]string, len(bundle.Aliases))
	for _, al := range bundle.Aliases {
		aliasMap[al.TagName] = al.Terms
	}
	require.Contains(t, aliasMap["1girl"], "女の子1人")
}
