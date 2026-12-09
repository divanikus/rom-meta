package catalogschema

import (
	"os"
	"path/filepath"
	"testing"

	"rommeta/internal/catalogfstest"
)

func TestDetectPlatformVersion(t *testing.T) {
	for _, packed := range []bool{false, true} {
		dir := t.TempDir()
		card := filepath.Join(dir, "Orbit")
		if err := os.MkdirAll(card, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(card, "game.yaml"), []byte("schema_version: 2\ntitle: Orbit\neditions: {}\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if packed {
			catalogfstest.Pack(t, dir)
		}
		if v, err := DetectPlatformVersion(dir); err != nil || v != 2 {
			t.Fatal(v, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "_catalog.yaml"), []byte("schema_version: 2\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if v, err := DetectPlatformVersion(dir); err != nil || v != 2 {
			t.Fatal(v, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "_platform.yaml"), []byte("name: Old\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := DetectPlatformVersion(dir); err == nil {
			t.Fatal("mixed headers accepted")
		}
	}
}
