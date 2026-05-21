package media

import (
	"errors"
	"net/http"
)

// mimeCategory groups MIMEs by purpose so we can apply different
// size caps to each (images vs. CSS vs. PDFs).
type mimeCategory struct {
	ext string
	cap int64
}

const (
	capImage = 5 * 1024 * 1024   // 5 MB
	capText  = 1 * 1024 * 1024   // 1 MB (CSS)
	capFont  = 1 * 1024 * 1024   // 1 MB
	capPDF   = 10 * 1024 * 1024  // 10 MB
)

// allowedMimes maps accepted MIME types to (stored extension, size cap).
// SVG, HTML, JS, WASM and archives are deliberately absent.
var allowedMimes = map[string]mimeCategory{
	"image/png":       {ext: "png", cap: capImage},
	"image/jpeg":      {ext: "jpg", cap: capImage},
	"image/webp":      {ext: "webp", cap: capImage},
	"image/gif":       {ext: "gif", cap: capImage},
	"text/css":        {ext: "css", cap: capText},
	"font/woff":       {ext: "woff", cap: capFont},
	"font/woff2":      {ext: "woff2", cap: capFont},
	"font/ttf":        {ext: "ttf", cap: capFont},
	"font/otf":        {ext: "otf", cap: capFont},
	"application/pdf": {ext: "pdf", cap: capPDF},
}

// ErrMimeNotAllowed signals an upload whose sniffed or claimed MIME
// is outside the allow-list.
var ErrMimeNotAllowed = errors.New("unsupported file type; allowed: PNG, JPEG, WebP, GIF, CSS, WOFF/WOFF2/TTF/OTF, PDF")

// ErrTooLarge signals an upload that exceeds the per-category cap.
var ErrTooLarge = errors.New("file exceeds its size limit")

// MaxUploadBytes is the hard cap across every category, used when
// sizing the multipart reader. Pick the largest category cap.
const MaxUploadBytes = capPDF

// DetectAndValidateMime sniffs the head of the upload, refuses it
// when the result (or the client-declared MIME) is outside the
// allow-list, and returns the canonical MIME we'll store. Returns
// the extension too so the caller can name the on-disk file.
func DetectAndValidateMime(head []byte, claimed string) (mime string, ext string, err error) {
	sniffed := http.DetectContentType(head)
	// DetectContentType returns e.g. "text/plain; charset=utf-8" for
	// CSS files — strip the charset suffix for the allow-list lookup.
	sniffedBase := stripParams(sniffed)
	cat, ok := allowedMimes[sniffedBase]
	if !ok {
		// Fallback: honour the claimed MIME if the sniffer returned
		// a generic text/plain but the caller claims CSS. CSS does
		// not have a magic number, so we have to trust the header.
		if claimed != "" {
			claimedBase := stripParams(claimed)
			if cc, ok := allowedMimes[claimedBase]; ok && claimedBase == "text/css" && sniffedBase == "text/plain" {
				return claimedBase, cc.ext, nil
			}
		}
		return "", "", ErrMimeNotAllowed
	}
	// Cross-check a non-empty claim — if the admin's browser says PNG
	// but the bytes sniff as JPEG, something's weird; refuse.
	if claimed != "" && stripParams(claimed) != sniffedBase {
		return "", "", ErrMimeNotAllowed
	}
	return sniffedBase, cat.ext, nil
}

// CapForMime returns the size cap for an already-validated MIME.
func CapForMime(mime string) int64 {
	if cat, ok := allowedMimes[stripParams(mime)]; ok {
		return cat.cap
	}
	return 0
}

func stripParams(mime string) string {
	for i := 0; i < len(mime); i++ {
		if mime[i] == ';' {
			return trimRight(mime[:i])
		}
	}
	return trimRight(mime)
}

func trimRight(s string) string {
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}
