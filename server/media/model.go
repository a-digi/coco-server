// Package media implements owner-scoped file uploads organised in
// folders and served via public URLs. It is framework-level and owns
// no HTTP routes — callers register their own handlers that delegate
// to this package's Store + Service.
//
// "Owner" is opaque from this package's point of view — it's just a
// UUID string that discriminates whose folders/files these are.
// Applications typically use an application id; other projects may
// use a workspace id, organisation id, or anything else.
package media

import "time"

// ContextBagKeyService is the DI key under which the Service lives.
// Callers resolve it via their DI bag when servicing HTTP requests.
const ContextBagKeyService = "coco.media.Service"

// MaxFolderDepth caps how deep the folder tree can nest. Counts
// starting at 1 for root-level folders; `a/b/c/d/e` hits the limit.
const MaxFolderDepth = 5

// Folder is a metadata-only node. ParentID is nil for root-level
// folders (children of the owner, not of another folder).
type Folder struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"owner_id"`
	ParentID  *string   `json:"parent_id"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
}

// File is a stored upload. OnDiskPath is relative to the uploads
// root and is never leaked to clients. PublicPath is populated on
// listing so callers can build URLs like
// `<base>/public/media/<public_path>` without another round-trip
// to resolve folder slugs.
type File struct {
	ID         string    `json:"id"`
	OwnerID    string    `json:"owner_id"`
	FolderID   *string   `json:"folder_id"`
	Filename   string    `json:"filename"`
	MimeType   string    `json:"mime_type"`
	SizeBytes  int64     `json:"size_bytes"`
	OnDiskPath string    `json:"-"`
	PublicPath string    `json:"public_path,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Listing is what ListChildren returns — folders + files at a single
// parent level, not recursive.
type Listing struct {
	Folders []Folder `json:"folders"`
	Files   []File   `json:"files"`
}
