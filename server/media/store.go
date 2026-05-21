package media

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/a-digi/coco-orm/orm"
)

type Store struct {
	db *sql.DB
}

func NewStore(dbm *orm.DatabaseManager) *Store {
	return &Store{db: dbm.Connector.DB}
}

var (
	ErrNotFound  = errors.New("media: not found")
	ErrSlugTaken = errors.New("media: name already taken")
	ErrNameTaken = errors.New("media: filename already taken in this folder")
	ErrTooDeep   = errors.New("media: folder nesting exceeds the maximum depth")
	ErrNotEmpty  = errors.New("media: folder is not empty")
)

// --- folders ---

// InsertFolder creates a new folder. Enforces uniqueness within the
// parent and the max-depth cap. `parentID` may be nil (root-level).
func (s *Store) InsertFolder(ownerID string, parentID *string, slug string) (Folder, error) {
	if err := ValidateFolderSlug(slug); err != nil {
		return Folder{}, err
	}
	if parentID != nil {
		depth, err := s.folderDepth(ownerID, *parentID)
		if err != nil {
			return Folder{}, err
		}
		if depth+1 > MaxFolderDepth {
			return Folder{}, ErrTooDeep
		}
	}
	var existing string
	row := s.db.QueryRow(
		`SELECT id FROM media_folders
		 WHERE owner_id = ? AND IFNULL(parent_id, '') = IFNULL(?, '') AND slug = ?`,
		ownerID, parentIDOrNull(parentID), slug,
	)
	if err := row.Scan(&existing); err == nil {
		return Folder{}, ErrSlugTaken
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Folder{}, fmt.Errorf("media: check folder uniqueness: %w", err)
	}

	f := Folder{
		ID:       newUUID(),
		OwnerID:  ownerID,
		ParentID: parentID,
		Slug:     slug,
	}
	_, err := s.db.Exec(
		`INSERT INTO media_folders (id, owner_id, parent_id, slug, created_at)
		 VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		f.ID, f.OwnerID, parentIDOrNull(parentID), f.Slug,
	)
	if err != nil {
		return Folder{}, fmt.Errorf("media: insert folder: %w", err)
	}
	return s.GetFolder(f.ID)
}

// GetFolder returns a folder row by id.
func (s *Store) GetFolder(id string) (Folder, error) {
	var f Folder
	var parent sql.NullString
	var created sql.NullString
	err := s.db.QueryRow(
		`SELECT id, owner_id, parent_id, slug, created_at
		 FROM media_folders WHERE id = ?`, id,
	).Scan(&f.ID, &f.OwnerID, &parent, &f.Slug, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Folder{}, ErrNotFound
		}
		return Folder{}, err
	}
	if parent.Valid && parent.String != "" {
		s := parent.String
		f.ParentID = &s
	}
	if created.Valid {
		if t, perr := parseTime(created.String); perr == nil {
			f.CreatedAt = t
		}
	}
	return f, nil
}

// ListChildren returns the folders + files that sit directly under
// the given parent (nil = owner root).
func (s *Store) ListChildren(ownerID string, parentID *string) (Listing, error) {
	out := Listing{Folders: []Folder{}, Files: []File{}}

	fRows, err := s.db.Query(
		`SELECT id, owner_id, parent_id, slug, created_at
		 FROM media_folders
		 WHERE owner_id = ? AND IFNULL(parent_id, '') = IFNULL(?, '')
		 ORDER BY slug ASC`,
		ownerID, parentIDOrNull(parentID),
	)
	if err != nil {
		return out, fmt.Errorf("media: list folders: %w", err)
	}
	defer fRows.Close()
	for fRows.Next() {
		var f Folder
		var parent sql.NullString
		var created sql.NullString
		if err := fRows.Scan(&f.ID, &f.OwnerID, &parent, &f.Slug, &created); err != nil {
			return out, fmt.Errorf("media: scan folder: %w", err)
		}
		if parent.Valid && parent.String != "" {
			s := parent.String
			f.ParentID = &s
		}
		if created.Valid {
			if t, perr := parseTime(created.String); perr == nil {
				f.CreatedAt = t
			}
		}
		out.Folders = append(out.Folders, f)
	}

	fileRows, err := s.db.Query(
		`SELECT id, owner_id, folder_id, filename, mime_type, size_bytes, on_disk_path, created_at
		 FROM media_files
		 WHERE owner_id = ? AND IFNULL(folder_id, '') = IFNULL(?, '')
		 ORDER BY filename ASC`,
		ownerID, parentIDOrNull(parentID),
	)
	if err != nil {
		return out, fmt.Errorf("media: list files: %w", err)
	}
	defer fileRows.Close()
	for fileRows.Next() {
		var f File
		var folder sql.NullString
		var created sql.NullString
		if err := fileRows.Scan(&f.ID, &f.OwnerID, &folder, &f.Filename, &f.MimeType, &f.SizeBytes, &f.OnDiskPath, &created); err != nil {
			return out, fmt.Errorf("media: scan file: %w", err)
		}
		if folder.Valid && folder.String != "" {
			s := folder.String
			f.FolderID = &s
		}
		if created.Valid {
			if t, perr := parseTime(created.String); perr == nil {
				f.CreatedAt = t
			}
		}
		if p, perr := s.BuildPublicPath(f); perr == nil {
			f.PublicPath = p
		}
		out.Files = append(out.Files, f)
	}
	return out, nil
}

// DeleteFolder drops a folder. When recursive=true, also purges every
// file + descendant folder inside. Returns the list of on-disk paths
// the caller should unlink. When recursive=false and the folder has
// any children, returns ErrNotEmpty.
func (s *Store) DeleteFolder(ownerID, folderID string, recursive bool) ([]string, error) {
	folder, err := s.GetFolder(folderID)
	if err != nil {
		return nil, err
	}
	if folder.OwnerID != ownerID {
		return nil, ErrNotFound
	}

	empty, err := s.folderIsEmpty(folderID)
	if err != nil {
		return nil, err
	}
	if !empty && !recursive {
		return nil, ErrNotEmpty
	}

	paths, err := s.collectDescendantFiles(folderID)
	if err != nil {
		return nil, err
	}
	ids, err := s.collectDescendantFolderIDs(folderID)
	if err != nil {
		return nil, err
	}
	ids = append(ids, folderID)

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM media_files WHERE folder_id = ?`, id); err != nil {
			return nil, fmt.Errorf("media: purge files: %w", err)
		}
	}
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM media_folders WHERE id = ?`, id); err != nil {
			return nil, fmt.Errorf("media: purge folders: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return paths, nil
}

// --- files ---

// InsertFile persists a freshly-uploaded file row. Enforces
// uniqueness of (owner_id, folder_id, filename).
func (s *Store) InsertFile(f File) (File, error) {
	if f.ID == "" {
		f.ID = newUUID()
	}
	var existing string
	row := s.db.QueryRow(
		`SELECT id FROM media_files
		 WHERE owner_id = ? AND IFNULL(folder_id, '') = IFNULL(?, '') AND filename = ?`,
		f.OwnerID, folderIDOrNull(f.FolderID), f.Filename,
	)
	if err := row.Scan(&existing); err == nil {
		return File{}, ErrNameTaken
	} else if !errors.Is(err, sql.ErrNoRows) {
		return File{}, fmt.Errorf("media: check file uniqueness: %w", err)
	}
	_, err := s.db.Exec(
		`INSERT INTO media_files
		 (id, owner_id, folder_id, filename, mime_type, size_bytes, on_disk_path, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		f.ID, f.OwnerID, folderIDOrNull(f.FolderID), f.Filename, f.MimeType, f.SizeBytes, f.OnDiskPath,
	)
	if err != nil {
		return File{}, fmt.Errorf("media: insert file: %w", err)
	}
	return s.GetFile(f.ID)
}

// GetFile returns a file row by id.
func (s *Store) GetFile(id string) (File, error) {
	var f File
	var folder sql.NullString
	var created sql.NullString
	err := s.db.QueryRow(
		`SELECT id, owner_id, folder_id, filename, mime_type, size_bytes, on_disk_path, created_at
		 FROM media_files WHERE id = ?`, id,
	).Scan(&f.ID, &f.OwnerID, &folder, &f.Filename, &f.MimeType, &f.SizeBytes, &f.OnDiskPath, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return File{}, ErrNotFound
		}
		return File{}, err
	}
	if folder.Valid && folder.String != "" {
		s := folder.String
		f.FolderID = &s
	}
	if created.Valid {
		if t, perr := parseTime(created.String); perr == nil {
			f.CreatedAt = t
		}
	}
	if p, perr := s.BuildPublicPath(f); perr == nil {
		f.PublicPath = p
	}
	return f, nil
}

// DeleteFile drops the row and returns the on-disk path so the
// caller can unlink. Missing → ErrNotFound.
func (s *Store) DeleteFile(ownerID, fileID string) (string, error) {
	f, err := s.GetFile(fileID)
	if err != nil {
		return "", err
	}
	if f.OwnerID != ownerID {
		return "", ErrNotFound
	}
	if _, err := s.db.Exec(`DELETE FROM media_files WHERE id = ?`, fileID); err != nil {
		return "", fmt.Errorf("media: delete file: %w", err)
	}
	return f.OnDiskPath, nil
}

// ResolveByPath walks `remainingPath` (e.g. "<ownerID>/<folder>/…/
// <filename>") down the folder tree and returns the matching file
// row. First segment is always the owner id. Missing folders or
// files return ErrNotFound.
func (s *Store) ResolveByPath(remainingPath string) (File, error) {
	parts := splitNonEmpty(remainingPath)
	if len(parts) < 2 {
		return File{}, ErrNotFound
	}
	ownerID := parts[0]
	segments := parts[1:]
	filename := segments[len(segments)-1]
	folderSlugs := segments[:len(segments)-1]

	var folderID *string
	for _, slug := range folderSlugs {
		var id string
		err := s.db.QueryRow(
			`SELECT id FROM media_folders
			 WHERE owner_id = ? AND IFNULL(parent_id, '') = IFNULL(?, '') AND slug = ?`,
			ownerID, parentIDOrNull(folderID), slug,
		).Scan(&id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return File{}, ErrNotFound
			}
			return File{}, fmt.Errorf("media: walk folder: %w", err)
		}
		next := id
		folderID = &next
	}

	var f File
	var folder sql.NullString
	var created sql.NullString
	err := s.db.QueryRow(
		`SELECT id, owner_id, folder_id, filename, mime_type, size_bytes, on_disk_path, created_at
		 FROM media_files
		 WHERE owner_id = ? AND IFNULL(folder_id, '') = IFNULL(?, '') AND filename = ?
		 LIMIT 1`,
		ownerID, folderIDOrNull(folderID), filename,
	).Scan(&f.ID, &f.OwnerID, &folder, &f.Filename, &f.MimeType, &f.SizeBytes, &f.OnDiskPath, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return File{}, ErrNotFound
		}
		return File{}, fmt.Errorf("media: resolve file: %w", err)
	}
	if folder.Valid && folder.String != "" {
		s := folder.String
		f.FolderID = &s
	}
	if created.Valid {
		if t, perr := parseTime(created.String); perr == nil {
			f.CreatedAt = t
		}
	}
	return f, nil
}

// BuildPublicPath returns the `ownerID/folder/…/filename` string for
// a file, suitable for appending to the file-server URL prefix.
// Walks the folder chain to collect slugs.
func (s *Store) BuildPublicPath(f File) (string, error) {
	segments := []string{f.Filename}
	parent := f.FolderID
	for parent != nil && *parent != "" {
		var slug string
		var next sql.NullString
		err := s.db.QueryRow(
			`SELECT slug, parent_id FROM media_folders WHERE id = ?`, *parent,
		).Scan(&slug, &next)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", ErrNotFound
			}
			return "", fmt.Errorf("media: walk up: %w", err)
		}
		segments = append([]string{slug}, segments...)
		if next.Valid && next.String != "" {
			n := next.String
			parent = &n
		} else {
			parent = nil
		}
	}
	segments = append([]string{f.OwnerID}, segments...)
	return joinPath(segments), nil
}

func splitNonEmpty(path string) []string {
	p := trimSlashes(path)
	if p == "" {
		return nil
	}
	out := make([]string, 0, 8)
	start := 0
	for i := 0; i < len(p); i++ {
		if p[i] == '/' {
			if i > start {
				out = append(out, p[start:i])
			}
			start = i + 1
		}
	}
	if len(p) > start {
		out = append(out, p[start:])
	}
	return out
}

func joinPath(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "/"
		}
		out += p
	}
	return out
}

func trimSlashes(s string) string {
	for len(s) > 0 && s[0] == '/' {
		s = s[1:]
	}
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// --- helpers ---

// folderDepth returns the 1-based depth of the given folder. Walks
// parent_id upward until root.
func (s *Store) folderDepth(ownerID, folderID string) (int, error) {
	depth := 0
	current := folderID
	for current != "" {
		depth++
		var parent sql.NullString
		err := s.db.QueryRow(
			`SELECT parent_id FROM media_folders WHERE id = ? AND owner_id = ?`,
			current, ownerID,
		).Scan(&parent)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return depth, ErrNotFound
			}
			return depth, err
		}
		if !parent.Valid || parent.String == "" {
			break
		}
		current = parent.String
		if depth > MaxFolderDepth+2 {
			return depth, ErrTooDeep
		}
	}
	return depth, nil
}

func (s *Store) folderIsEmpty(folderID string) (bool, error) {
	var fCount, dCount int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM media_files WHERE folder_id = ?`, folderID,
	).Scan(&fCount); err != nil {
		return false, err
	}
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM media_folders WHERE parent_id = ?`, folderID,
	).Scan(&dCount); err != nil {
		return false, err
	}
	return fCount == 0 && dCount == 0, nil
}

func (s *Store) collectDescendantFolderIDs(rootID string) ([]string, error) {
	var out []string
	queue := []string{rootID}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		rows, err := s.db.Query(`SELECT id FROM media_folders WHERE parent_id = ?`, parent)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, id)
			queue = append(queue, id)
		}
		rows.Close()
	}
	return out, nil
}

func (s *Store) collectDescendantFiles(rootID string) ([]string, error) {
	ids, err := s.collectDescendantFolderIDs(rootID)
	if err != nil {
		return nil, err
	}
	ids = append(ids, rootID)
	var paths []string
	for _, id := range ids {
		rows, err := s.db.Query(`SELECT on_disk_path FROM media_files WHERE folder_id = ?`, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return nil, err
			}
			paths = append(paths, p)
		}
		rows.Close()
	}
	return paths, nil
}

func parentIDOrNull(p *string) interface{} {
	if p == nil || *p == "" {
		return nil
	}
	return *p
}

func folderIDOrNull(p *string) interface{} {
	return parentIDOrNull(p)
}

func parseTime(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("media: unparseable timestamp %q", s)
}
