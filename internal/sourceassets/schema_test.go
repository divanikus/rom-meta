package sourceassets

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSchemaBlocksMediaBeforeDownload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("requested artwork for future card") }))
	defer server.Close()
	root := t.TempDir()
	writeGame(t, root, "Console", "Example", "schema_version: 99\ntitle: Example\nreleases: {USA: {}}\nsources:\n  igdb:\n    matches:\n      - release: USA\n        media:\n          box_front:\n            - url: \""+server.URL+"/box.png\"\n")
	if _, err := Fetch(Options{DataRoot: root, Source: "igdb", Apply: true}); err == nil || !strings.Contains(err.Error(), "schema_version") {
		t.Fatal(err)
	}
}
