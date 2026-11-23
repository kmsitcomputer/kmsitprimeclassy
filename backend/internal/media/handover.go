package media

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// LegacyExpeditionHandoverSQL identifies older expedition handovers in the
// shared shipment proof collection. The enclosing query aliases media as m.
const LegacyExpeditionHandoverSQL = `m.collection = 'shipment_proof' AND EXISTS (
	SELECT 1 FROM shipments sh WHERE sh.id = m.mediable_id
		AND sh.shipping_provider_code = 'rajaongkir'
		AND JSON_UNQUOTE(JSON_EXTRACT(sh.provider_meta, '$.handover.media_id')) = CAST(m.id AS CHAR)
)`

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
