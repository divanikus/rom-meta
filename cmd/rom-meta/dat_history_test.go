package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfstest"
)

func TestDATRecordedImport(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "example.dat")
	input := `<datafile><header><name>Console</name><author>No-Intro</author><version>1</version></header><game name="Orbit (USA)"><rom name="Orbit.bin" size="1" crc="12345678"/></game></datafile>`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(apply bool) string {
		t.Helper()
		args := []string{"dat", "import", path, "--data-root", root, "--platform", "Console", "--history"}
		if apply {
			args = append(args, "--apply")
		}
		code, out := commandOutput(t, args...)
		if code != 0 || !strings.Contains(out, "Local history (Console)") || !strings.Contains(out, "peak bytes") {
			t.Fatalf("%d %s", code, out)
		}
		return out
	}
	list := func(n int) []catalogfold.HistoryEntry {
		t.Helper()
		rows, err := catalogfold.HistoryList(t.Context(), root, "Console", "")
		if err != nil || len(rows) != n {
			t.Fatal(rows, err)
		}
		return rows
	}
	reverse := func(id, action string) string {
		t.Helper()
		preview, err := catalogfold.PreviewReverse(t.Context(), root, id)
		if err != nil || !preview.Eligible || preview.Action != action {
			t.Fatal(preview, err)
		}
		result, err := catalogfold.ApplyReverse(t.Context(), root, id, action, preview.Revision, "cli", false)
		if err != nil || !result.Published {
			t.Fatal(result, err)
		}
		return result.ID
	}
	platform := filepath.Join(root, "platforms", "Console")
	run(false)
	if _, err := os.Lstat(platform); !os.IsNotExist(err) {
		t.Fatal("preview created platform", err)
	}
	list(0)
	out := run(true)
	created := list(1)[0]
	if !strings.Contains(out, created.ID) || created.Kind != "dat" || created.Origin != "cli" {
		t.Fatal(out, created)
	}
	game := filepath.Join(platform, "Orbit", "game.yaml")
	before, err := os.ReadFile(game)
	if err != nil {
		t.Fatal(err)
	}
	undo := reverse(created.ID, "undo")
	if _, err := os.Lstat(platform); !os.IsNotExist(err) {
		t.Fatal("undo left platform", err)
	}
	reverse(undo, "redo")
	if got, err := os.ReadFile(game); err != nil || !bytes.Equal(before, got) {
		t.Fatal("redo lost original DAT bytes", err)
	}
	run(true)
	list(3)
	input = strings.Replace(input, "</datafile>", `<game name="Garden (USA)"><rom name="Garden.bin" size="2" crc="87654321"/></game></datafile>`, 1)
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	run(false)
	list(3)
	run(true)
	refreshed := list(4)[0]
	if refreshed.Kind != "dat" {
		t.Fatal(refreshed)
	}
	extra := filepath.Join(platform, "Garden", "game.yaml")
	if _, err := os.Stat(extra); err != nil {
		t.Fatal(err)
	}
	reverse(refreshed.ID, "undo")
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Fatal("refresh undo left extra card", err)
	}
	if got, err := os.ReadFile(game); err != nil || !bytes.Equal(before, got) {
		t.Fatal("refresh changed unrelated card", err)
	}
}

func TestDATRecordedDiscSetsPacked(t *testing.T) {
	root := t.TempDir()
	platform := filepath.Join(root, "platforms", "Optical")
	card := filepath.Join(platform, "Orbit")
	if err := os.MkdirAll(card, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(platform, "_platform.yaml"), []byte("authority: {source: redump}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	game := `title: Orbit
releases:
  One: {authority: {source: redump, entry_name: Orbit (Disc 1)}}
  Two: {authority: {source: redump, entry_name: Orbit (Disc 2)}}
`
	if err := os.WriteFile(filepath.Join(card, "game.yaml"), []byte(game), 0644); err != nil {
		t.Fatal(err)
	}
	catalogfstest.Pack(t, platform)
	pack := filepath.Join(card, "metadata.zip")
	before, err := os.ReadFile(pack)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"dat", "disc-sets", "--data-root", root, "--history"}
	if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, "1 additions") || !strings.Contains(out, "peak bytes") {
		t.Fatal(code, out)
	}
	if data, err := os.ReadFile(pack); err != nil || !bytes.Equal(before, data) {
		t.Fatal("preview modified pack", err)
	}
	for range 2 {
		if code, out := commandOutput(t, append(args, "--apply")...); code != 0 {
			t.Fatal(code, out)
		}
	}
	rows, err := catalogfold.HistoryList(t.Context(), root, "", "")
	if err != nil || len(rows) != 1 || rows[0].Kind != "disc-set" {
		t.Fatal(rows, err)
	}
	p, err := catalogfold.PreviewReverse(t.Context(), root, rows[0].ID)
	if err != nil || !p.Eligible {
		t.Fatal(p, err)
	}
	if _, err = catalogfold.ApplyReverse(t.Context(), root, p.ID, "undo", p.Revision, "cli", false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(pack); err != nil || !bytes.Equal(before, data) {
		t.Fatal("undo modified original pack", err)
	}
}

func TestDATRecordedMAMERefused(t *testing.T) {
	input, _ := datDispatchFixture(t)
	root := t.TempDir()
	code, out := commandOutput(t, "dat", "import", input, "--member", "selected.dat", "--data-root", root, "--offline", "--history", "--apply")
	if code == 0 || !strings.Contains(out, "history cannot cover") {
		t.Fatal(code, out)
	}
	if _, err := os.Stat(filepath.Join(root, "platforms")); !os.IsNotExist(err) {
		t.Fatal("MAME published despite unsupported history", err)
	}
}
