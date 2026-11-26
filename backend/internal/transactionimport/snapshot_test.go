package transactionimport

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotIntegrity(t *testing.T) {
	store := SnapshotStore{PrivateRoot: t.TempDir()}
	input := []byte("canonical snapshot")
	key, digest, err := store.Put(input)
	if err != nil {
		t.Fatalf("snapshot put: %v", err)
	}
	actual, err := store.Get(key, digest)
	if err != nil || !bytes.Equal(actual, input) {
		t.Fatalf("read: %q %v", actual, err)
	}
	if _, err := store.Get("../"+key, digest); !errors.Is(err, ErrSnapshotIntegrity) {
		t.Fatalf("unsafe key: %v", err)
	}
	if err := os.WriteFile(filepath.Join(store.PrivateRoot, "transaction-import-snapshots", key), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(key, digest); !errors.Is(err, ErrSnapshotIntegrity) {
		t.Fatalf("tampered content: %v", err)
	}
}

func TestSnapshotRejectsSymlinkedNamespaceDirectory(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	directory := filepath.Join(root, "transaction-import-snapshots")
	if err := os.Symlink(outside, directory); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	store := SnapshotStore{PrivateRoot: root}
	if _, _, err := store.Put([]byte("source data")); !errors.Is(err, ErrSnapshotIntegrity) {
		t.Fatalf("Put through symlink err=%v", err)
	}
}
