package imaging

import (
	"slices"

	"github.com/h2non/filetype"
	"github.com/h2non/filetype/matchers/isobmff"
)

var typeAVIF = filetype.AddType("avif", "image/avif")

var supportedImageExts = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
	"image/avif": ".avif",
	"image/bmp":  ".bmp",
}

func init() {
	// h2non/filetype v1.1.3 does not register AVIF by default; register it via isobmff.
	filetype.AddMatcher(typeAVIF, matchAVIF)
}

func matchAVIF(buf []byte) bool {
	if !isobmff.IsISOBMFF(buf) {
		return false
	}
	majorBrand, _, compatibleBrands := isobmff.GetFtyp(buf)
	if majorBrand == "avif" || majorBrand == "avis" {
		return true
	}
	return slices.Contains(compatibleBrands, "avif") || slices.Contains(compatibleBrands, "avis")
}

// DetectImage identifies the MIME type and canonical file extension from image magic bytes.
// Only safe raster formats explicitly allowlisted in supportedImageExts are accepted.
func DetectImage(head []byte) (mimeType string, ext string, ok bool) {
	if len(head) == 0 {
		return "", "", false
	}
	kind, err := filetype.Match(head)
	if err != nil || kind == filetype.Unknown {
		return "", "", false
	}
	canonicalExt, allowed := supportedImageExts[kind.MIME.Value]
	if !allowed {
		return "", "", false
	}
	return kind.MIME.Value, canonicalExt, true
}
