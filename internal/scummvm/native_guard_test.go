package scummvm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/atomicfile"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
)

func TestImportPreservesExistingV1AndRenamesItsBundles(t *testing.T) {
	o := savedOptions(t, "scumm:one First game\n")
	o.Apply, o.Schema = true, 1
	result, err := Import(o)
	if err != nil || result.Schema != 1 {
		t.Fatalf("explicit v1: %+v %v", result, err)
	}
	dir := filepath.Join(o.DataRoot, "platforms", Platform)
	folder := filepath.Join(dir, "First game")
	original, err := os.ReadFile(filepath.Join(folder, "game.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, qualifiedFolder("First game", "scumm:one"))
	if err := os.Rename(folder, legacy); err != nil {
		t.Fatal(err)
	}
	moved, err := RenameFolders(RenameFoldersOptions{DataRoot: o.DataRoot, Apply: true})
	if err != nil || moved.Renamed != 1 {
		t.Fatalf("rename v1: %+v %v", moved, err)
	}
	after, err := os.ReadFile(filepath.Join(folder, "game.yaml"))
	if err != nil || !bytes.Equal(after, original) {
		t.Fatalf("rename rewrote the v1 card: %v\n%s", err, after)
	}
	if err := os.WriteFile(o.ListFile, []byte("scumm:one First game\nscumm:two Second game\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o.Schema = 2
	if _, err := Import(o); err == nil || !strings.Contains(err.Error(), "conflicts with requested schema") {
		t.Fatalf("v1 accepted a v2 import: %v", err)
	}
	assertAbsent(t, filepath.Join(dir, "Second game"))
	o.Schema = 0
	result, err = Import(o)
	if err != nil || result.Schema != 1 || result.Added != 1 {
		t.Fatalf("default refresh into v1: %+v %v", result, err)
	}
	for _, name := range []string{"First game", "Second game"} {
		b, err := os.ReadFile(filepath.Join(dir, name, "game.yaml"))
		if err != nil || catalogschema.RequireV1(b) != nil || !bytes.Contains(b, []byte("\nscummvm:")) {
			t.Fatalf("invalid v1 card %s: %v\n%s", name, err, b)
		}
	}
}

func TestImportAndRenameScummVMPackedV2(t *testing.T) {
	o := savedOptions(t, "scumm:one First game\n")
	o.Apply = true
	dir := filepath.Join(o.DataRoot, "platforms", Platform)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, catalogfs.Marker), []byte(catalogfs.MarkerContent), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Import(o)
	if err != nil || result.Schema != 2 || result.Added != 1 {
		t.Fatalf("packed v2: %+v %v", result, err)
	}
	folder := filepath.Join(dir, "First game")
	media := []byte("existing packed album art")
	if err := atomicfile.WriteFile(filepath.Join(folder, "media", "cover.launchbox.jpg"), media, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.ListFile, []byte("scumm:one First game revised\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err = Import(o)
	if err != nil || result.Schema != 2 || result.Updated != 1 {
		t.Fatalf("packed v2 refresh: %+v %v", result, err)
	}
	assertAbsent(t, filepath.Join(folder, "game.yaml"))
	before := folderBundleContents(t, dir)
	legacy := filepath.Join(dir, qualifiedFolder("First game revised", "scumm:one"))
	if err := os.Rename(folder, legacy); err != nil {
		t.Fatal(err)
	}
	moved, err := RenameFolders(RenameFoldersOptions{DataRoot: o.DataRoot, Apply: true})
	if err != nil || moved.Renamed != 1 {
		t.Fatalf("rename packed v2: %+v %v", moved, err)
	}
	after := folderBundleContents(t, dir)
	for path, contents := range before["scumm:one"] {
		if after["scumm:one"][path] != contents {
			t.Fatalf("rename rewrote packed member file %s", path)
		}
	}
	art, err := catalogfs.ReadFile(filepath.Join(folder, "media", "cover.launchbox.jpg"))
	if err != nil || !bytes.Equal(art, media) {
		t.Fatalf("packed media lost: %v, %q", err, art)
	}
	cards, err := catalogmodel.ReadNativePlatform(dir)
	if err != nil || len(cards) != 1 {
		t.Fatalf("invalid packed v2 graph: %+v %v", cards, err)
	}
	edition, release, ok := cards[0].Default()
	if !ok || edition != "base" || release != "First game" {
		t.Fatalf("packed refresh lost metadata anchor: %+v", cards[0])
	}
	payload := cards[0].Game.Editions[edition].Releases[release].ScummVM
	if payload == nil || payload.Extra["list_title"].Value != "First game revised" {
		t.Fatalf("packed refresh lost metadata anchor or provenance: %+v", cards[0])
	}
	result, err = Import(o)
	if err != nil || result.WrittenFiles != 0 {
		t.Fatalf("packed v2 repeat changed files: %+v %v", result, err)
	}
}

func TestScummVMRejectsMixedCardOrRegisterBeforeWriting(t *testing.T) {
	for name, contents := range map[string]string{
		"Mixed/game.yaml":         "title: Other\nreleases: {Other: {}}\n",
		"First/fingerprints.yaml": "schema_version: 1\nitems: []\n",
	} {
		t.Run(name, func(t *testing.T) {
			o := savedOptions(t, "scumm:one First\n")
			o.Apply = true
			if _, err := Import(o); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(o.DataRoot, "platforms", Platform)
			path := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(o.ListFile, []byte("scumm:one First\nscumm:two Second\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Import(o); err == nil || !strings.Contains(err.Error(), "schema") {
				t.Fatalf("accepted mixed input: %v", err)
			}
			if _, err := RenameFolders(RenameFoldersOptions{DataRoot: o.DataRoot, Apply: true}); err == nil {
				t.Fatal("rename accepted mixed input")
			}
			assertAbsent(t, filepath.Join(dir, "Second"))
		})
	}
}

func TestScummVMRenameChecksNativeCompanionReferences(t *testing.T) {
	o := savedOptions(t, "scumm:one First\n")
	o.Apply = true
	if _, err := Import(o); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(o.DataRoot, "platforms", Platform)
	folder := filepath.Join(dir, "First")
	legacy := qualifiedFolder("First", "scumm:one")
	if err := os.Rename(folder, filepath.Join(dir, legacy)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, legacy, "game.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, []byte("discs:\n  second: {title: Second}\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	companion := "schema_version: 2\ntitle: Other\ndiscs: {first: {}}\neditions:\n  base:\n    releases:\n      Other:\n        disc_set:\n          discs:\n            - {number: 1, disc: first}\n            - {number: 2, disc: second, card: \"" + legacy + "\"}\n"
	if err := atomicfile.WriteFile(filepath.Join(dir, "Other", "game.yaml"), []byte(companion), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogmodel.ReadNativePlatform(dir); err != nil {
		t.Fatalf("invalid companion fixture: %v", err)
	}
	result, err := RenameFolders(RenameFoldersOptions{DataRoot: o.DataRoot, Apply: true})
	if err == nil || !strings.Contains(err.Error(), "missing or invalid companion card") || result.PlanPath != "" || result.Renamed != 0 {
		t.Fatalf("rename accepted a broken companion: %+v %v", result, err)
	}
	assertAbsent(t, folder)
	if current, err := os.ReadFile(path); err != nil || !bytes.HasPrefix(current, data) {
		t.Fatalf("rename damaged original card: %s %v", current, err)
	}
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent: %v", path, err)
	}
}

func TestRefreshUpdatesMigratedScummVMProvenanceInPlace(t *testing.T) {
	o := savedOptions(t, "scumm:one New official title\n")
	o.Apply = true
	dir := filepath.Join(o.DataRoot, "platforms", Platform)
	path := filepath.Join(dir, "My folder", "game.yaml")
	data := `schema_version: 2
title: Curated title
aliases: [Earlier title]
scummvm: {id: "scumm:one", list_title: Earlier title, legacy_note: keep}
editions:
  curated:
    releases:
      My release:
        authority: {source: scummvm, entry_id: "scumm:one"}
        scummvm: {id: "scumm:one", list_title: Earlier title, payload_note: keep}
sources:
  launchbox:
    matches:
      - title: Preserved provider title
        targets: [{edition: curated, release: My release}]
`
	if err := atomicfile.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Import(o)
	if err != nil || result.Schema != 2 || result.Updated != 1 || result.Added != 0 {
		t.Fatalf("migrated v2 refresh: %+v %v", result, err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(current)
	if strings.Count(text, "list_title: New official title") != 2 {
		t.Fatalf("refresh left stale provenance:\n%s", current)
	}
	for _, keep := range []string{"Curated title", "Earlier title", "legacy_note: keep", "payload_note: keep", "curated", "My release", "Preserved provider title"} {
		if !strings.Contains(text, keep) {
			t.Errorf("refresh dropped %q:\n%s", keep, current)
		}
	}
	replay, err := Import(o)
	if err != nil || replay.WrittenFiles != 0 {
		t.Fatalf("migrated v2 replay changed files: %+v %v", replay, err)
	}
}
