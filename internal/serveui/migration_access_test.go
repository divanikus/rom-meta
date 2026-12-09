package serveui

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserMigrationAccess(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"platforms", ".rommeta"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	h, err := HandlerWithEditing(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".rommeta", "migration-pending"), []byte("private-transaction"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/api/platforms", "/api/stats", "/api/game", "/media", "/api/catalog/edit", "/api/catalog/history-apply", "/api/catalog/history-preview", "/api/catalog/history-expire"} {
		method := "GET"
		if strings.HasPrefix(route, "/api/catalog/") {
			method = "POST"
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, route, nil))
		if w.Code != 503 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private-transaction") {
			t.Fatal(route, w.Code, w.Header(), w.Body.String())
		}
	}
	for _, route := range []string{"/api/catalog/history", "/api/catalog/history-usage"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", route, nil))
		if w.Code != 200 {
			t.Fatal(route, w.Code, w.Body.String())
		}
	}
}
