package transactionimport

import (
	"errors"
	"testing"
)

func TestTemplateWorkbookReturnsApprovedBoundedCopies(t *testing.T) {
	for _, kind := range []string{"blank", "example"} {
		first, name, err := TemplateWorkbook(kind)
		if err != nil || len(first) == 0 || name == "" {
			t.Fatalf("template %q: name=%q bytes=%d err=%v", kind, name, len(first), err)
		}
		first[0] ^= 0xff
		second, _, err := TemplateWorkbook(kind)
		if err != nil || second[0] == first[0] {
			t.Fatalf("template %q was not returned as a defensive copy", kind)
		}
	}
	if _, _, err := TemplateWorkbook("other"); !errors.Is(err, ErrTemplateNotFound) {
		t.Fatalf("unknown template error=%v", err)
	}
}
