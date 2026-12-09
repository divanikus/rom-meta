package catalogapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCachedAPIMigrationAccess(t *testing.T) {
	token := strings.Repeat("s", 32)
	snapshot, _, _ := fixture(t)
	lookup, q, _, _ := lookupFixture(t)
	if w := lookupRequest(lookup, "POST", "/v1/lookup", token, q); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, root := range []string{snapshot.root, lookup.options.Export.DataRoot} {
		dir := filepath.Join(root, ".rommeta")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "migration-pending"), []byte("private-transaction"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if w := request(snapshot, "GET", "/v1/selection", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := lookupRequest(lookup, "GET", "/v1/health", "", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, w := range []*httptest.ResponseRecorder{
		request(snapshot, "GET", "/v1/selection", token),
		request(snapshot, "GET", "/v1/health", token),
		lookupRequest(lookup, "GET", "/v1/health", token, nil),
		lookupRequest(lookup, "GET", "/v1/platforms", token, nil),
		lookupRequest(lookup, "POST", "/v1/lookup", token, q),
		lookupRequest(lookup, "POST", "/v1/export", token, q),
	} {
		if w.Code != 503 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private-transaction") {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
	}
	if _, err := NewLookup(lookup.options); err == nil {
		t.Fatal("lookup opened an interrupted catalog")
	}
	if err := os.Remove(filepath.Join(lookup.options.Export.DataRoot, ".rommeta", "migration-pending")); err != nil {
		t.Fatal(err)
	}
	if w := lookupRequest(lookup, "POST", "/v1/lookup", token, q); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(snapshot, "GET", "/v1/selection", token); w.Code != 503 {
		t.Fatal(w.Code)
	}
}
