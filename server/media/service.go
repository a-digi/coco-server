package media

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Service is the handler-facing facade. Wires Store + uploads root.
type Service struct {
	Store *Store
	Root  string
}

// NewService prepares the uploads root and returns a Service bound
// to it.
func NewService(store *Store, root string) (*Service, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("media: create uploads root %q: %w", root, err)
	}
	return &Service{Store: store, Root: root}, nil
}

// StoreUpload validates MIME + size, slugifies the filename, writes
// the bytes to disk, and records the row. On any post-disk-write
// failure the file is unlinked so we don't leak orphans.
func (s *Service) StoreUpload(
	ownerID string,
	folderID *string,
	rawFilename string,
	claimedMime string,
	data []byte,
) (File, error) {
	if int64(len(data)) > MaxUploadBytes {
		return File{}, ErrTooLarge
	}
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	mime, ext, err := DetectAndValidateMime(head, claimedMime)
	if err != nil {
		return File{}, err
	}
	if int64(len(data)) > CapForMime(mime) {
		return File{}, ErrTooLarge
	}

	filename := SlugifyFilename(rawFilename)
	// Ensure the filename carries the extension that matches the
	// validated MIME — paste-safe, admin can't sneak a .html that
	// gets served as PNG.
	if filepath.Ext(filename) == "" {
		filename = filename + "." + ext
	}

	diskName := newUUID() + "." + ext
	ownerDir := filepath.Join(s.Root, ownerID)
	if err := os.MkdirAll(ownerDir, 0o755); err != nil {
		return File{}, fmt.Errorf("media: ensure owner dir: %w", err)
	}
	absPath := filepath.Join(ownerDir, diskName)
	if err := os.WriteFile(absPath, data, 0o644); err != nil {
		return File{}, fmt.Errorf("media: write file: %w", err)
	}
	rel := filepath.Join(ownerID, diskName)

	row := File{
		OwnerID:    ownerID,
		FolderID:   folderID,
		Filename:   filename,
		MimeType:   mime,
		SizeBytes:  int64(len(data)),
		OnDiskPath: rel,
	}
	stored, err := s.Store.InsertFile(row)
	if err != nil {
		// DB insert failed — clean up the orphan on disk.
		_ = os.Remove(absPath)
		return File{}, err
	}
	return stored, nil
}

// Resolve implements the fileserver.Resolver interface — the
// Service doubles as a file-server resolver so callers can plug it
// straight into a `/public/media/**` route without writing an
// adapter. `remainingPath` looks like
// `<ownerID>/<folder>/.../<filename>`.
func (s *Service) Resolve(remainingPath string) ([]byte, string, error) {
	f, err := s.Store.ResolveByPath(remainingPath)
	if err != nil {
		return nil, "", err
	}
	data, err := s.readRelative(f.OnDiskPath)
	if err != nil {
		return nil, "", err
	}
	return data, f.MimeType, nil
}

// ReadFile returns the bytes + stored MIME for a file id.
func (s *Service) ReadFile(fileID string) ([]byte, string, error) {
	f, err := s.Store.GetFile(fileID)
	if err != nil {
		return nil, "", err
	}
	data, err := s.readRelative(f.OnDiskPath)
	if err != nil {
		return nil, "", err
	}
	return data, f.MimeType, nil
}

// DeleteFile removes the row and unlinks the bytes on disk.
func (s *Service) DeleteFile(ownerID, fileID string) error {
	rel, err := s.Store.DeleteFile(ownerID, fileID)
	if err != nil {
		return err
	}
	return s.removeRelative(rel)
}

// DeleteFolder removes the folder and every descendant (when
// recursive=true). Unlinks on-disk files for every removed row.
func (s *Service) DeleteFolder(ownerID, folderID string, recursive bool) error {
	paths, err := s.Store.DeleteFolder(ownerID, folderID, recursive)
	if err != nil {
		return err
	}
	for _, rel := range paths {
		_ = s.removeRelative(rel)
	}
	return nil
}

// readRelative reads a path relative to the uploads root, refusing
// any path that tries to escape via traversal.
func (s *Service) readRelative(rel string) ([]byte, error) {
	full := filepath.Join(s.Root, rel)
	clean := filepath.Clean(full)
	rootClean := filepath.Clean(s.Root) + string(os.PathSeparator)
	if len(clean) < len(rootClean) || clean[:len(rootClean)] != rootClean {
		return nil, errors.New("media: path escapes uploads root")
	}
	return os.ReadFile(clean)
}

func (s *Service) removeRelative(rel string) error {
	full := filepath.Join(s.Root, rel)
	clean := filepath.Clean(full)
	rootClean := filepath.Clean(s.Root) + string(os.PathSeparator)
	if len(clean) < len(rootClean) || clean[:len(rootClean)] != rootClean {
		return errors.New("media: path escapes uploads root")
	}
	if err := os.Remove(clean); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("media: remove file: %w", err)
	}
	return nil
}
