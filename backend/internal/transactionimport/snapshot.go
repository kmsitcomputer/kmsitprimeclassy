package transactionimport

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const MaxSnapshotBytes = 32 << 20
const MaxSnapshotRootBytes = 4096

var ErrSnapshotIntegrity = errors.New("invalid import snapshot")

// SnapshotStore uses a directory on the private media disk. Authorization is
// checked by the caller against the batch and namespace before accessing a key.
type SnapshotStore struct {
	PrivateRoot string
}

// Put publishes the file atomically without replacing an existing snapshot.
// The caller persists the returned digest separately from the file.
func (s SnapshotStore) Put(payload []byte) (string, [32]byte, error) {
	root := strings.TrimSpace(s.PrivateRoot)
	if len(payload) == 0 || len(payload) > MaxSnapshotBytes || root == "" || len(root) > MaxSnapshotRootBytes || !filepath.IsAbs(root) {
		return "", [32]byte{}, ErrSnapshotIntegrity
	}
	rootInfo, err := os.Lstat(root)
	if err == nil && (rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir()) {
		return "", [32]byte{}, ErrSnapshotIntegrity
	}
	if err != nil && !os.IsNotExist(err) {
		return "", [32]byte{}, err
	}
	if err != nil && os.IsNotExist(err) {
		if err := os.MkdirAll(root, 0700); err != nil {
			return "", [32]byte{}, err
		}
		if err := os.Chmod(root, 0700); err != nil {
			return "", [32]byte{}, err
		}
		rootInfo, err = os.Lstat(root)
		if err != nil {
			return "", [32]byte{}, err
		}
	}
	if rootInfo == nil {
		return "", [32]byte{}, ErrSnapshotIntegrity
	}
	if strings.Contains(filepath.Clean(root), ".."+string(filepath.Separator)) {
		return "", [32]byte{}, ErrSnapshotIntegrity
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", [32]byte{}, err
	}
	key := hex.EncodeToString(id)
	directory := filepath.Join(root, "transaction-import-snapshots")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", [32]byte{}, err
	}
	info, err := os.Lstat(directory)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", [32]byte{}, ErrSnapshotIntegrity
	}
	if err := os.Chmod(directory, 0700); err != nil {
		return "", [32]byte{}, err
	}
	f, err := os.CreateTemp(directory, ".capture-")
	if err != nil {
		return "", [32]byte{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(payload); err != nil {
		return "", [32]byte{}, err
	}
	if err := f.Sync(); err != nil {
		return "", [32]byte{}, err
	}
	if err := f.Close(); err != nil {
		return "", [32]byte{}, err
	}
	if err := os.Link(f.Name(), filepath.Join(directory, key)); err != nil {
		return "", [32]byte{}, err
	}
	return key, sha256.Sum256(payload), nil
}

// PutAtKey writes a caller-generated opaque snapshot ID, used when the
// database batch ID is the public source handle. Existing files are never replaced.
func (s SnapshotStore) PutAtKey(key string, payload []byte) ([32]byte, error) {
	raw, err := hex.DecodeString(key)
	if err != nil || len(raw) != 16 || hex.EncodeToString(raw) != key || len(payload) == 0 || len(payload) > MaxSnapshotBytes {
		return [32]byte{}, ErrSnapshotIntegrity
	}
	root := strings.TrimSpace(s.PrivateRoot)
	if root == "" || !filepath.IsAbs(root) || len(root) > MaxSnapshotRootBytes {
		return [32]byte{}, ErrSnapshotIntegrity
	}
	if info, err := os.Lstat(root); err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
		return [32]byte{}, ErrSnapshotIntegrity
	} else if err != nil && !os.IsNotExist(err) {
		return [32]byte{}, err
	}
	directory := filepath.Join(root, "transaction-import-snapshots")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return [32]byte{}, err
	}
	info, err := os.Lstat(directory)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return [32]byte{}, ErrSnapshotIntegrity
	}
	if err := os.Chmod(directory, 0700); err != nil {
		return [32]byte{}, err
	}
	f, err := os.CreateTemp(directory, ".capture-")
	if err != nil {
		return [32]byte{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(payload); err != nil {
		return [32]byte{}, err
	}
	if err := f.Sync(); err != nil {
		return [32]byte{}, err
	}
	if err := f.Close(); err != nil {
		return [32]byte{}, err
	}
	if err := os.Link(f.Name(), filepath.Join(directory, key)); err != nil {
		if !os.IsExist(err) {
			return [32]byte{}, err
		}
		previous, readErr := s.Get(key, sha256.Sum256(payload))
		if readErr != nil || !bytes.Equal(previous, payload) {
			return [32]byte{}, ErrSnapshotIntegrity
		}
	}
	return sha256.Sum256(payload), nil
}

func (s SnapshotStore) Get(key string, expected [32]byte) ([]byte, error) {
	raw, err := hex.DecodeString(key)
	root := strings.TrimSpace(s.PrivateRoot)
	if err != nil || len(raw) != 16 || hex.EncodeToString(raw) != key || root == "" || len(root) > MaxSnapshotRootBytes || !filepath.IsAbs(root) {
		return nil, ErrSnapshotIntegrity
	}
	directory := filepath.Join(root, "transaction-import-snapshots")
	if info, err := os.Lstat(directory); err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, ErrSnapshotIntegrity
	}
	info, err := os.Lstat(filepath.Join(directory, key))
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, ErrSnapshotIntegrity
	}
	f, err := os.Open(filepath.Join(directory, key))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSnapshotBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > MaxSnapshotBytes || sha256.Sum256(data) != expected {
		return nil, ErrSnapshotIntegrity
	}
	return data, nil
}

// Delete removes a snapshot only when its opaque key has the exact expected
// checksum. It is intended for compensation before a batch has been committed.
func (s SnapshotStore) Delete(key string, expected [32]byte) error {
	if _, err := s.Get(key, expected); err != nil {
		return err
	}
	raw, err := hex.DecodeString(key)
	if err != nil || len(raw) != 16 || hex.EncodeToString(raw) != key {
		return ErrSnapshotIntegrity
	}
	root := strings.TrimSpace(s.PrivateRoot)
	path := filepath.Join(root, "transaction-import-snapshots", key)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return ErrSnapshotIntegrity
	}
	return os.Remove(path)
}
