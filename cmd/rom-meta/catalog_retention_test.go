package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/cataloghistory"
)

func TestCatalogHistoryExpirationCLI(t *testing.T) {
	root := t.TempDir()
	cmd := func(expected int, args ...string) string {
		t.Helper()
		code, output := commandOutput(t, append(append([]string{"catalog", "history"}, args...), "--data-root", root)...)
		if code != expected {
			t.Fatalf("%v result %d: %s", args, code, output)
		}
		return output
	}
	for _, card := range []string{"Example USA", "Example Japan"} {
		dir := filepath.Join(root, "platforms", "Console", card)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for file, data := range map[string]string{"game.yaml": "title: Example\nreleases:\n  " + card + ": {}\nsources:\n  launchbox:\n    matches:\n      - database_id: '123'\n        title: Example\n", "fingerprints.yaml": "items: []\n"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if code, out := commandOutput(t, "catalog", "fold", "--data-root", root, "--history", "--keep-backup", "--apply"); code != 0 {
		t.Fatal(code, out)
	}
	var usage cataloghistory.Usage
	if out := cmd(0, "usage", "--json"); json.Unmarshal([]byte(out), &usage) != nil || usage.Records != 1 || usage.ObjectBytes == 0 {
		t.Fatal(out)
	}
	const cutoff = "2099-01-01"
	cmd(2, "expire")
	cmd(2, "expire", "--before", cutoff, "--apply")
	cmd(2, "expire", "--before", cutoff, "--revision", "not-a-preview")
	cmd(2, "usage", "--apply")
	var plan cataloghistory.Expiration
	if out := cmd(0, "expire", "--before", cutoff, "--json"); json.Unmarshal([]byte(out), &plan) != nil || plan.Applied || len(plan.IDs) != 1 || plan.Objects == 0 {
		t.Fatal(out)
	}
	cmd(2, "expire", "--before", "2099-01-02", "--revision", plan.Revision, "--apply")
	lock := filepath.Join(root, ".rommeta", "catalog-write.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if out := cmd(2, "expire", "--before", cutoff, "--revision", plan.Revision, "--apply"); !strings.Contains(out, "busy") {
		t.Fatal(out)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(cmd(0, "show", plan.IDs[0]), "committed") {
		t.Fatal("preview modified history")
	}
	cmd(0, "expire", "--before", cutoff, "--revision", plan.Revision, "--apply")
	cmd(2, "expire", "--before", cutoff, "--revision", plan.Revision, "--apply")
	if !strings.Contains(cmd(0, "show", plan.IDs[0]), "expired") {
		t.Fatal("expected explicit expiration")
	}
	cmd(2, "undo", plan.IDs[0], "--apply")
	if out := cmd(0, "usage", "--json"); json.Unmarshal([]byte(out), &usage) != nil || usage.Expired != 1 || usage.ObjectBytes != 0 {
		t.Fatal(out)
	}
	if dirs, err := os.ReadDir(filepath.Join(root, "backups")); err != nil || len(dirs) != 1 {
		t.Fatal(dirs, err)
	}
}
