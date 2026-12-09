package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaBlocksVariantStaging(t *testing.T) {
	o, m, dir := testFixture(t)
	name := filepath.Join(dir, "game.yaml")
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	put(t, name, append([]byte("schema_version: 2\n"), data...))
	saveLinks(t, o, m)
	o.Apply = true
	if r, err := run(o); err == nil || r == nil || !strings.Contains(strings.Join(r.Errors, " "), "schema_version") {
		t.Fatal(r, err)
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal("created output")
	}
}
