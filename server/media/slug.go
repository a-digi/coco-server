package media

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// folderSlugPattern: lowercase start, then letters / digits / dashes /
// underscores. Nothing with a leading dot or a path separator.
var folderSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_\-]*$`)

// ValidateFolderSlug checks a single-segment folder name. Trims
// whitespace, lowercases, and runs the regex. Returns nil when ok.
func ValidateFolderSlug(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return errors.New("folder name is required")
	}
	if len(s) > 60 {
		return errors.New("folder name must be at most 60 characters")
	}
	if !folderSlugPattern.MatchString(s) {
		return errors.New("folder name may contain only lowercase letters, digits, dashes and underscores; must start with a letter or digit")
	}
	return nil
}

// filenamePattern allows the folder charset plus dots for extensions.
// Leading dots forbidden (no `.hidden` style names).
var filenamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_\-\.]*$`)

// SlugifyFilename turns an admin-uploaded filename into a storable
// one. Lowercases, replaces runs of disallowed characters with
// dashes, preserves a trailing `.<ext>` when present. Falls back to
// a random name when the input is empty or unfixable.
func SlugifyFilename(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return randomID()
	}
	// Replace every non-allowed rune with a dash.
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z',
			r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	cleaned := strings.Trim(b.String(), "-.")
	cleaned = strings.TrimLeft(cleaned, "_")
	if cleaned == "" || !filenamePattern.MatchString(cleaned) {
		return randomID()
	}
	if len(cleaned) > 120 {
		cleaned = cleaned[:120]
	}
	return cleaned
}

// randomID generates a 16-byte hex UUID-ish name. Used when a file
// arrives with no usable name.
func randomID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "file"
	}
	return hex.EncodeToString(buf)
}

// newUUID returns a hyphen-grouped 16-byte hex identifier for table
// primary keys. Same shape the rest of the codebase uses.
func newUUID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "00000000-0000-0000-0000-000000000000"
	}
	hx := hex.EncodeToString(buf)
	return fmt.Sprintf("%s-%s-%s-%s-%s", hx[:8], hx[8:12], hx[12:16], hx[16:20], hx[20:32])
}
