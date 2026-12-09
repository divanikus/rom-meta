package catalogfold

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
)

func TestEditEditionsNativeRoundTrip(t *testing.T) {
	const beforeGame = `schema_version: 2
title: Game
default_edition: base
editions:
  base:
    default_release: Game Special (USA)
    releases:
      Standard: {}
      Game Special (USA): {}
`
	const beforeFP = `schema_version: 2
items:
  - edition: base
    release: Game Special (USA)
    file: {name: Special.bin, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
`
	const form = `platform: Example
editions:
  - {from: Game, game: Game, edition: special, title: Game Special, releases: [Game Special (USA)]}
`
	for _, layout := range []string{"loose", "packed"} {
		t.Run(layout, func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Example")
			header := filepath.Join(dir, "_platform.yaml")
			writeFoldFile(t, header, "schema_version: 2\nname: Example\n")
			writeFoldFile(t, filepath.Join(dir, "Game", "game.yaml"), beforeGame)
			writeFoldFile(t, filepath.Join(dir, "Game", "fingerprints.yaml"), beforeFP)
			writeFoldFile(t, filepath.Join(dir, "Game", "media", "box-front.manual.jpg"), "original cover")
			writeFoldFile(t, filepath.Join(dir, "Other", "game.yaml"), "schema_version: 2\ntitle: Other\neditions: {base: {releases: {retail: {}}}}\n")
			if layout == "packed" {
				catalogfstest.Pack(t, dir)
			}
			before := migrationDigest(t, dir)
			path := filepath.Join(t.TempDir(), "decisions.yaml")
			migrationWrite(t, path, form)

			preview, err := EditEditions(ctx, root, "Example", path, "", false)
			if err != nil || preview.Published || preview.Revision == "" || preview.Editions != 1 || !slices.Equal(preview.Cards, []string{"Game"}) || migrationDigest(t, dir) != before {
				t.Fatal(preview, err)
			}
			if _, err := os.Stat(filepath.Join(root, ".rommeta")); !os.IsNotExist(err) {
				t.Fatalf("preview created history or staging: %v", err)
			}
			cardDir := filepath.Join(dir, "Game")
			collision := filepath.Join(cardDir, "media", "SpEcIaL")
			if layout == "packed" {
				const member = "media/SpEcIaL/box-front.local.jpg"
				file := filepath.Join(t.TempDir(), "cover.jpg")
				migrationWrite(t, file, "synthetic edition media")
				if err := catalogfs.PutFiles(cardDir, map[string]string{member: file}, nil); err != nil {
					t.Fatal(err)
				}
				pack, err := catalogfs.PackName(member)
				if err != nil {
					t.Fatal(err)
				}
				collision = filepath.Join(cardDir, pack)
			} else if err := os.Mkdir(collision, 0755); err != nil {
				t.Fatal(err)
			}
			if _, err := EditEditions(ctx, root, "Example", path, "", false); err == nil || !strings.Contains(err.Error(), "media path") {
				t.Fatal("preview accepted existing media owner", err)
			}
			if _, err := EditEditions(ctx, root, "Example", path, preview.Revision, true); err == nil || !strings.Contains(err.Error(), "media path") {
				t.Fatal("apply accepted existing media owner", err)
			}
			if err := os.Remove(collision); err != nil {
				t.Fatal(err)
			}
			migrationWrite(t, path, form+"# changed after preview\n")
			if _, err := EditEditions(ctx, root, "Example", path, preview.Revision, true); err == nil || !strings.Contains(err.Error(), "stale") || migrationDigest(t, dir) != before {
				t.Fatal("stale decisions", err)
			}
			migrationWrite(t, path, form)
			migrationWrite(t, header, "schema_version: 2\nname: Example\n# refreshed after preview\n")
			changedBaseline := migrationDigest(t, dir)
			if _, err := EditEditions(ctx, root, "Example", path, preview.Revision, true); err == nil || !strings.Contains(err.Error(), "stale") || migrationDigest(t, dir) != changedBaseline {
				t.Fatal("stale metadata", err)
			}

			preview, err = EditEditions(ctx, root, "Example", path, "", false)
			if err != nil {
				t.Fatal(err)
			}
			done, err := EditEditions(ctx, root, "Example", path, preview.Revision, true)
			if err != nil || !done.Published || done.ID == "" || done.Revision != preview.Revision {
				t.Fatal(done, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			after := migrationDigest(t, dir)
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 2 || after == changedBaseline {
				t.Fatal(cards, err)
			}
			c := cards[0]
			e, r, ok := c.Default()
			if c.Folder != "Game" || !ok || e != "special" || r != "Game Special (USA)" ||
				c.Game.Editions["special"].Title != "Game Special" || c.Fingerprints.Items[0].Edition != "special" {
				t.Fatal(c.Game)
			}
			undo := reverseOnce(t, root, done.ID, "undo")
			if migrationDigest(t, dir) != changedBaseline {
				t.Fatal("inexact undo")
			}
			redo := reverseOnce(t, root, undo, "redo")
			if migrationDigest(t, dir) != after {
				t.Fatal("inexact redo")
			}
			reverseOnce(t, root, redo, "undo")
			if migrationDigest(t, dir) != changedBaseline {
				t.Fatal("inexact undo after redo")
			}
		})
	}
}
