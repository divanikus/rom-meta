package main

import (
	"path/filepath"
	"testing"
)

func TestEditionApplyCLI(t *testing.T) {
	for _, args := range [][]string{{}, {"--platform", "Console", "--apply", "--decisions", "x"}, {"--platform", "Console", "--template", "--json"}, {"--platform", "Console", "--template", "--decisions", "x"}, {"--platform", "Console", "--template", "--platform", "Again"}, {"--platform", "../Console", "--template"}} {
		if err := runCatalog(append([]string{"edition-apply"}, args...)); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	root := filepath.Join(t.TempDir(), "empty")
	args := []string{"catalog", "edition-apply", "--platform", "Console", "--data-root", root, "--decisions", "x", "--apply", "--revision", "x"}
	if _, ok := catalogReaderRoot(args); ok {
		t.Fatal("outer reader lock")
	}
	if _, ok := catalogWriterRoot(args); ok {
		t.Fatal("outer writer lock")
	}
	if err := runCatalog([]string{"edition-apply", "--help"}); err != nil {
		t.Fatal(err)
	}
}
