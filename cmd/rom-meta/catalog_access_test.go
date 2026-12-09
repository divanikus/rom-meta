package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIMigrationAccess(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"platforms", ".rommeta"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".rommeta", "migration-pending"), []byte("private-transaction"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"catalog", "inspect", "--platform", "Example", "--data-root", root},
		{"catalog", "fold", "--apply", "--data-root=" + root},
		{"catalog", "history", "undo", "some-id", "--data-root", root},
		{"catalog", "history", "expire", "--before", "2026-01-01", "--data-root", root},
		{"validate", root},
		{"init", root, "--force-config"},
		{"export", "-data-root", root},
		{"platforms", "list", "--data-root", root},
	} {
		code, out := commandOutput(t, args...)
		if code != 2 || !strings.Contains(out, "migration pending") || strings.Contains(out, "private-transaction") {
			t.Fatal(args, code, out)
		}
	}
	for _, args := range [][]string{
		{"catalog", "history", "--data-root", root, "--json"},
		{"catalog", "history", "usage", "--data-root", root, "--json"},
		{"catalog", "history", "undo", "--help"},
		{"platforms", "list", "--data-root", t.TempDir()},
	} {
		if code, out := commandOutput(t, args...); code != 0 {
			t.Fatal(args, code, out)
		}
	}
}
