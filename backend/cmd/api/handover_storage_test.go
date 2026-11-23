package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/media"
)

func TestPublicStorageExcludesLegacyHandoverProof(t *testing.T) {
	root := t.TempDir()
	for _, collection := range []string{media.FulfillmentHandoverProof, media.ExpeditionHandoverProof, "product_image"} {
		dir := filepath.Join(root, "media", collection)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "fixture.png"), []byte("synthetic"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	handler := publicStorageHandler(http.NotFoundHandler(), root, nil)
	for _, test := range []struct {
		path string
		want int
	}{
		{media.URL("media/" + media.FulfillmentHandoverProof + "/fixture.png"), http.StatusNotFound},
		{media.URL("media/" + media.FulfillmentHandoverProof + "/"), http.StatusNotFound},
		{media.URL("media/" + media.ExpeditionHandoverProof + "/fixture.png"), http.StatusNotFound},
		{media.URL("media/product_image/fixture.png"), http.StatusOK},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, test.path, nil))
		if response.Code != test.want {
			t.Errorf("%s = %d, want %d", test.path, response.Code, test.want)
		}
	}
}
