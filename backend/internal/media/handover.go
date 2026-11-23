package media

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// OpenHandoverProof also reads legacy proofs from the public disk. These paths
// for private collections are excluded from static serving. Callers authorize
// the proof and its business context before opening any stored path.
func OpenHandoverProof(collection, disk, storedPath string) (*os.File, error) {
	if !IsPrivateHandoverCollection(collection) && collection != "shipment_proof" {
		return nil, fs.ErrNotExist
	}
	prefix := "media/" + collection + "/"
	name, ok := strings.CutPrefix(storedPath, prefix)
	if !ok || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\") {
		return nil, fs.ErrNotExist
	}

	var root string
	switch disk {
	case "local":
		root = filepath.Join(filepath.Dir(Root), "private")
	case "public":
		root = Root
	default:
		return nil, fs.ErrNotExist
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Open(filepath.FromSlash(prefix + name))
}
