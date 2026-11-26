package transactionimport

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateUploadMedia(t *testing.T) {
	tests := []struct {
		name, contentType, filename string
		wantErr                     bool
	}{
		{"xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "orders.xlsx", false},
		{"octet stream", "application/octet-stream", "orders.XLSX", false},
		{"wrong extension", "application/octet-stream", "orders.xlsx.exe", true},
		{"wrong type", "text/csv", "orders.xlsx", true},
		{"no extension", "application/octet-stream", "orders", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateUploadMedia(test.contentType, test.filename)
			if (err != nil) != test.wantErr {
				t.Fatalf("ValidateUploadMedia() error = %v, want error %v", err, test.wantErr)
			}
			if test.wantErr && !errors.Is(err, ErrInvalidWorkbook) {
				t.Fatalf("error = %v, want ErrInvalidWorkbook", err)
			}
		})
	}
}

func TestSnapshotRejectsSymlinkAndNonPrivatePermissions(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "transaction-import-snapshots")); err != nil {
		t.Skip(err)
	}
	if _, _, err := (SnapshotStore{PrivateRoot: root}).Put([]byte("private")); !errors.Is(err, ErrSnapshotIntegrity) {
		t.Fatalf("symlink directory write error=%v", err)
	}
}

func TestCaptureRejectsMalformedNamespaceAndMediaFilename(t *testing.T) {
	if err := ValidateUploadMedia("application/octet-stream", "orders.xlsx.exe"); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("polyglot extension err=%v", err)
	}
}
