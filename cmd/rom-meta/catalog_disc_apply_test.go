package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
)

func TestDiscApplyCommand(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console", "Duo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "game.yaml"), `schema_version: 2
title: Duo
editions: {}
discs:
  Duo (Disc 1): {hold: disc fragment without an accepted set, regions: [USA], authority: {source: redump, entry_name: Duo (Disc 1), serial: G1}}
  Duo (Disc 2): {hold: disc fragment without an accepted set, regions: [USA], authority: {source: redump, entry_name: Duo (Disc 2), serial: G2}}
migration_review:
  source: deferred-discs-v1
  default_release: Duo (Disc 1)
  reasons:
    - 'default_release: "Duo (Disc 1)" has no playable release'
    - 'entry "Duo (Disc 1)": disc fragment without an accepted set'
    - 'entry "Duo (Disc 2)": disc fragment without an accepted set'
`)
	write(filepath.Join(dir, "fingerprints.yaml"), `schema_version: 2
items:
  - disc: Duo (Disc 1)
    file: {name: a.bin, size: 31, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
  - disc: Duo (Disc 2)
    file: {name: b.bin, size: 32, sha1: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb}
`)
	args := []string{"catalog", "disc-apply", "--platform", "Console", "--data-root", root}
	for _, tail := range [][]string{{}, {"--template", "--json"}, {"--template", "--apply", "--revision", "x"}, {"--decisions", "x", "--apply"}, {"--decisions", "x", "--revision", "x"}, {"--template", "--decisions", "x"}, {"--platform", "Console", "--template"}} {
		if code, _ := commandOutput(t, append(args, tail...)...); code == 0 {
			t.Fatal(tail)
		}
	}
	code, form := commandOutput(t, append(args, "--template")...)
	if code != 0 || !strings.Contains(form, "confirmed: false") {
		t.Fatal(code, form)
	}
	path := filepath.Join(t.TempDir(), "decisions.yaml")
	write(path, strings.Replace(form, "confirmed: false", "confirmed: true", 1))
	args = append(args, "--decisions", path, "--json")
	var plan catalogfold.DiscEditReport
	code, out := commandOutput(t, args...)
	if code != 0 || json.Unmarshal([]byte(out), &plan) != nil || plan.Published || plan.Revision == "" || plan.Sets != 1 {
		t.Fatal(code, out)
	}
	args = append(args, "--apply", "--revision", plan.Revision)
	if _, ok := catalogWriterRoot(args); ok {
		t.Fatal("outer writer lock")
	}
	if _, ok := catalogReaderRoot(args); ok {
		t.Fatal("outer reader lease")
	}
	var pub catalogfold.DiscEditReport
	code, out = commandOutput(t, args...)
	if code != 0 || json.Unmarshal([]byte(out), &pub) != nil || !pub.Published || pub.ID == "" {
		t.Fatal(code, out)
	}
	if code, _ := commandOutput(t, args...); code == 0 {
		t.Fatal("replayed decision")
	}
}
