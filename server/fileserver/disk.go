package fileserver

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// DiskResolver is a batteries-included Resolver that serves files
// straight from a filesystem root. The URL's path remainder is
// joined under the configured root, traversal is blocked, and the
// MIME is inferred from the extension (with a magic-number fallback
// for unknown extensions).
//
// Use cases: serving bundled admin assets, static marketing pages,
// whatever doesn't need a database in the loop.
type DiskResolver struct {
	Root string
}

// NewDiskResolver returns a resolver bound to `root`. The directory
// is expected to exist.
func NewDiskResolver(root string) *DiskResolver {
	return &DiskResolver{Root: root}
}

// Resolve implements the Resolver interface.
func (d *DiskResolver) Resolve(remainingPath string) ([]byte, string, error) {
	if d.Root == "" {
		return nil, "", errors.New("disk resolver: root not configured")
	}
	// Guard: refuse any obvious traversal attempts before touching disk.
	if strings.Contains(remainingPath, "..") {
		return nil, "", NotFound
	}
	full := filepath.Join(d.Root, remainingPath)
	clean := filepath.Clean(full)
	rootClean := filepath.Clean(d.Root) + string(os.PathSeparator)
	if len(clean) < len(rootClean) || clean[:len(rootClean)] != rootClean {
		return nil, "", NotFound
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return nil, "", NotFound
	}
	return data, detectMime(clean, data), nil
}

func detectMime(path string, data []byte) string {
	if mt := mime.TypeByExtension(filepath.Ext(path)); mt != "" {
		return mt
	}
	return http.DetectContentType(data)
}
