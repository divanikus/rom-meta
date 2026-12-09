package dat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
)

func TestSchemaBlocksDATRefresh(t *testing.T) {
	for _, packed := range []bool{false, true} {
		input := writeTempDAT(t, "Nintendo - Nintendo 64 (BigEndian).dat", sampleDAT)
		root := t.TempDir()
		opts := ImportOptions{DataRoot: root, Apply: true}
		if _, err := Import(input, opts); err != nil {
			t.Fatal(err)
		}
		platform := filepath.Join(root, "platforms", "Nintendo - Nintendo 64")
		path := filepath.Join(platform, "Star Fox 64", "game.yaml")
		data := "schema_version: 3\n" + readText(t, path)
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
		if packed {
			catalogfstest.Pack(t, platform)
		}
		if _, err := Import(input, opts); err == nil || !strings.Contains(err.Error(), "schema_version") {
			t.Fatal(packed, err)
		}
		if after, err := catalogfs.ReadFile(path); err != nil || string(after) != data {
			t.Fatal("overwrote future card", err)
		}
	}
}
