package catalogschema

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportVersion(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Console")
	check := func(requested, want int) {
		t.Helper()
		got, err := ImportVersion(dir, requested)
		if (err != nil) != (want == 0) || got != want {
			t.Fatalf("request %d got %d, %v; want %d", requested, got, err, want)
		}
	}
	check(0, 2)
	check(1, 1)
	check(2, 2)
	check(3, 0)
	if err := os.MkdirAll(filepath.Join(dir, "Game"), 0755); err != nil {
		t.Fatal(err)
	}
	check(0, 2)
	put := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("Game/game.yaml", "title: Legacy\nreleases: {}\n")
	check(0, 1)
	check(1, 1)
	check(2, 0)
	put("Game/game.yaml", "schema_version: 2\ntitle: Native\neditions: {}\n")
	check(0, 2)
	check(1, 0)
	check(2, 2)
	put("_platform.yaml", "schema_version: 2\n")
	put("_catalog.yaml", "schema_version: 1\n")
	check(0, 0)
	check(1, 0)
	check(2, 0)
	put("_catalog.yaml", "schema_version: 9\n")
	check(0, 0)
}
