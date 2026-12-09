package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogInspectPortable(t *testing.T) {
	root := t.TempDir()
	platform := filepath.Join(root, "platforms", "Console")
	put := func(folder, data string) {
		dir := filepath.Join(platform, folder)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "game.yaml"), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("Old", "title: Old\nreleases:\n  'Demo (Disc 1)': {}\n")
	put("_New", `schema_version: 2
title: New
editions:
  base:
    releases:
      eu:
        authority: {source: example, entry_id: "0001"}
discs:
  incomplete: {hold: incomplete set}
variants:
  fan: {kind: translation}
`)
	register := filepath.Join(platform, "_New", "fingerprints.yaml")
	const fingerprints = `items:
  - edition: base
    release: eu
    file: {name: Original.bin, size: 120, sha1: "1111111111111111111111111111111111111111"}
  - {edition: base, release: eu, file: {name: Alternate.bin}}
  - {variant: fan, file: {name: Fan.bin}}
  - {variant: fan, file: {name: Other.bin, size: 120}}
  - {variant: fan, file: {name: Known.bin, size: 120, sha1: "2222222222222222222222222222222222222222"}}
`
	if err := os.WriteFile(register, []byte(fingerprints), 0644); err != nil {
		t.Fatal(err)
	}
	args := []string{"catalog", "inspect", "--data-root", root, "--platform", "Console"}
	code, out := commandOutput(t, append(args, "--json")...)
	var rows []inspectedCard
	if code != 0 || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 2 {
		t.Fatalf("%d %q", code, out)
	}
	if rows[0].Version != 1 || rows[0].Discs != 1 || rows[0].Releases != 0 || len(rows[0].Holds) == 0 {
		t.Fatal(out)
	}
	if rows[1].Version != 2 || rows[1].Discs != 1 || rows[1].Releases != 1 ||
		rows[1].Fingerprints != 5 || rows[1].FilenameHints != 3 || rows[1].DefaultRelease != "eu" || len(rows[1].Holds) != 1 {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"filename_hints":0`) || !strings.Contains(out, `"filename_hints":3`) {
		t.Fatalf("missing hint counts in %s", out)
	}
	if strings.Contains(out, `"id":`) || strings.Contains(out, `"entries":`) {
		t.Fatalf("obsolete inspection fields in %s", out)
	}
	if code, text := commandOutput(t, args...); code != 0 || !strings.Contains(text, "incomplete set") || !strings.Contains(text, "_New [v2]") ||
		!strings.Contains(text, "5 fingerprints (3 filename hints)") || strings.Contains(text, "provisional") {
		t.Fatal(code, text)
	}
	if data, err := os.ReadFile(register); err != nil || string(data) != fingerprints {
		t.Fatal("inspection changed fingerprint evidence", err)
	}
	if code, text := commandOutput(t, "catalog", "inspect", "--help"); code != 0 || !strings.Contains(text, "filename hints") {
		t.Fatal(code, text)
	}
	for _, bad := range [][]string{append(args, "--apply"), {"catalog", "inspect", "--data-root", root, "--platform", ".."}, {"catalog", "inspect", "--data-root", root}} {
		if code, text := commandOutput(t, bad...); code == 0 {
			t.Fatal(bad, text)
		}
	}
	for _, name := range []string{".rommeta", "config", "platforms/Console/_index.sqlite", "platforms/Console/_catalog-revision"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	put("Future", "schema_version: 99\n")
	if code, out := commandOutput(t, args...); code == 0 || !strings.Contains(out, "Future") || !strings.Contains(out, "schema_version") {
		t.Fatal(code, out)
	}
}

// A missing v2 header must not weaken v1's requirements for modified bytes.
func TestCatalogInspectLegacyVariantNeedsHash(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console", "Classic")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"game.yaml":         "title: Classic\nreleases: {original: {}}\nvariants: {fan: {kind: translation}}\n",
		"fingerprints.yaml": "items: [{variant: fan, file: {name: Fan.bin}}]\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	code, out := commandOutput(t, "catalog", "inspect", "--data-root", root, "--platform", "Console", "--json")
	if code == 0 || !strings.Contains(out, "strong payload hash") {
		t.Fatal(code, out)
	}
}
