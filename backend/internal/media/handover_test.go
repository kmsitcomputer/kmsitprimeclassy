package media

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenHandoverProofReadsNewAndLegacyFiles(t *testing.T) {
	storage := t.TempDir()
	oldRoot := Root
	SetRoot(filepath.Join(storage, "public"))
	t.Cleanup(func() { SetRoot(oldRoot) })

	for _, fixture := range []struct {
		name, collection, disk, directory string
	}{
		{"warehouse private", FulfillmentHandoverProof, "local", "private"},
		{"warehouse legacy", FulfillmentHandoverProof, "public", "public"},
		{"expedition private", ExpeditionHandoverProof, "local", "private"},
		{"expedition legacy", "shipment_proof", "public", "public"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			storedPath := "media/" + fixture.collection + "/proof.png"
			path := filepath.Join(storage, fixture.directory, filepath.FromSlash(storedPath))
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(fixture.name), 0o640); err != nil {
				t.Fatal(err)
			}
			file, err := OpenHandoverProof(fixture.collection, fixture.disk, storedPath)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			content, err := io.ReadAll(file)
			if err != nil || string(content) != fixture.name {
				t.Fatalf("file content = %q, error = %v", content, err)
			}
		})
	}
}
