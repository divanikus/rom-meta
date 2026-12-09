package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectAddonVolumes(t *testing.T) {
	root := t.TempDir()
	write := func(folder, doc string) {
		dir := filepath.Join(root, "platforms", "Console", folder)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "game.yaml"), []byte(doc), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("Voices", `schema_version: 3
title: Voice packs
addon_for: {card: Orbit}
editions:
  base:
    default_release: first
    releases: {first: {}, second: {}, third: {}}
`)
	args := []string{"catalog", "inspect", "--data-root", root, "--platform", "Console"}
	for _, linked := range []bool{false, true} {
		if linked {
			write("Orbit", "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {jp: {}}}}\n")
		}
		code, out := commandOutput(t, append(args, "--json")...)
		var rows []inspectedCard
		if code != 0 || json.Unmarshal([]byte(out), &rows) != nil || len(rows) == 0 {
			t.Fatal(code, out)
		}
		a := rows[len(rows)-1]
		if a.Version != 3 || a.AddonFor != "Orbit" || a.AddonUnresolved == linked || a.DefaultRelease != "first" || a.Releases != 3 || a.DiscSets != 0 || len(a.Holds) != 0 {
			t.Fatal(out)
		}
		if linked && (len(rows) != 2 || strings.Join(rows[0].Addons, ",") != "Voices") {
			t.Fatal(out)
		}
		code, out = commandOutput(t, args...)
		if code != 0 || !strings.Contains(out, "Add-on for Orbit") || strings.Contains(out, "parent card unavailable") == linked {
			t.Fatal(out)
		}
	}
}
