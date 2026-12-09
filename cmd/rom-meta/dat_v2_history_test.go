package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogchanges"
	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogmodel"
)

func TestDATV2History(t *testing.T) {
	for _, layout := range []string{"loose", "packed"} {
		t.Run(layout, func(t *testing.T) {
			root := t.TempDir()
			platform := filepath.Join(root, "platforms", "Console")
			input := filepath.Join(t.TempDir(), "snapshot.dat")
			if layout == "packed" {
				// An empty platform can already have a chosen storage layout.
				if err := os.MkdirAll(platform, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(platform, catalogfs.Marker), []byte(catalogfs.MarkerContent), 0644); err != nil {
					t.Fatal(err)
				}
			}
			const a, b = "Orbit (USA) (Beta 6)", "Orbit (USA) (Beta 7)"
			snapshot := func(first, second string) {
				t.Helper()
				doc := fmt.Sprintf(`<datafile><header><name>Console</name><author>No-Intro</author><version>1</version></header>
					<game id="z007" name="%[1]s"><rom name="%[1]s.bin" size="4096" sha1="%[3]s"/></game>
					<game id="z008" name="%[2]s"><rom name="%[2]s.bin" size="4096" sha1="%[4]s"/></game>
					</datafile>`, first, second, strings.Repeat("a", 40), strings.Repeat("b", 40))
				if err := os.WriteFile(input, []byte(doc), 0600); err != nil {
					t.Fatal(err)
				}
			}
			run := func(args ...string) string {
				t.Helper()
				code, out := commandOutput(t, append(args, "--data-root", root)...)
				if code != 0 {
					t.Fatalf("%v: exit %d: %s", args, code, out)
				}
				return out
			}
			ingest := func(apply bool) string {
				t.Helper()
				args := []string{"dat", "import", input, "--platform", "Console", "--history"}
				if apply {
					args = append(args, "--apply")
				}
				return run(args...)
			}
			history := func(n int) []catalogfold.HistoryEntry {
				t.Helper()
				rows, err := catalogfold.HistoryList(t.Context(), root, "Console", "")
				if err != nil || len(rows) != n {
					t.Fatalf("want %d transactions, got %d: %v", n, len(rows), err)
				}
				return rows
			}
			reverse := func(action, id string) string {
				t.Helper()
				var preview catalogfold.HistoryEntry
				out := run("catalog", "history", action, id, "--json")
				if err := json.Unmarshal([]byte(out), &preview); err != nil || !preview.Eligible || preview.Revision == "" || preview.Action != action {
					t.Fatalf("preview %s: %v %s", action, err, out)
				}
				var result catalogfold.ReverseResult
				out = run("catalog", "history", action, id, "--revision", preview.Revision, "--apply", "--json")
				if err := json.Unmarshal([]byte(out), &result); err != nil || !result.Published || result.ID == "" || result.Reverses != id || result.Action != action {
					t.Fatalf("apply %s: %v %s", action, err, out)
				}
				return result.ID
			}
			tree := func() map[string]string {
				t.Helper()
				if _, err := os.Lstat(platform); os.IsNotExist(err) {
					return nil
				}
				got := exportTree(t, platform)
				// Derived state is invalidated independently by the catalog writer.
				delete(got, catalogchanges.RevisionFile)
				delete(got, "_index.sqlite")
				return got
			}
			checkTree := func(want map[string]string) {
				t.Helper()
				got := tree()
				if (got == nil) != (want == nil) || !maps.Equal(got, want) {
					t.Fatalf("platform content: got %+v, want %+v", got, want)
				}
			}
			initial := tree()
			snapshot(a, b)
			ingest(false)
			checkTree(initial)
			history(0)
			out := ingest(true)
			created := history(1)[0]
			if !strings.Contains(out, created.ID) || created.Kind != "dat" || created.Origin != "cli" {
				t.Fatal(out, created)
			}
			original := tree()
			ingest(true)
			checkTree(original)
			history(1)
			undo := reverse("undo", created.ID)
			checkTree(initial)
			reverse("redo", undo)
			checkTree(original)

			cards, err := catalogmodel.ReadNativePlatform(platform)
			if err != nil || len(cards) != 1 {
				t.Fatalf("want one native card: %v %v", cards, err)
			}
			game := filepath.Join(platform, cards[0].Folder)
			if layout == "packed" {
				if _, err := os.Stat(filepath.Join(game, "metadata.zip")); err != nil {
					t.Fatal(err)
				}
			}
			cover := func(key string) string {
				return filepath.Join(game, "media", key, "box-front.manual.jpg")
			}
			for key, id := range map[string]string{a: "z007", b: "z008"} {
				if layout == "loose" {
					if err := os.MkdirAll(filepath.Dir(cover(key)), 0755); err != nil {
						t.Fatal(err)
					}
				}
				if err := catalogfs.WriteFile(cover(key), []byte(id), 0644); err != nil {
					t.Fatal(err)
				}
			}
			checkOwners := func(first, second string) {
				t.Helper()
				cards, err := catalogmodel.ReadNativePlatform(platform)
				if err != nil || len(cards) != 1 || cards[0].Game.Editions["base"] == nil {
					t.Fatalf("reading result: %v %v", cards, err)
				}
				for key, id := range map[string]string{first: "z007", second: "z008"} {
					release := cards[0].Game.Editions["base"].Releases[key]
					if release == nil || release.Authority["entry_id"].Value != id {
						t.Fatalf("wrong owner for %q: %+v", key, release)
					}
					if got, err := catalogfs.ReadFile(cover(key)); err != nil || string(got) != id {
						t.Fatalf("cover of %q: got %q, %v, want %s", key, got, err, id)
					}
				}
			}
			checkOwners(a, b)
			before := tree()
			snapshot(b, a)
			ingest(false)
			history(3)
			checkTree(before)
			out = ingest(true)
			swap := history(4)[0]
			if swap.Kind != "dat" || !strings.Contains(out, swap.ID) {
				t.Fatal(out, swap)
			}
			checkOwners(b, a)
			after := tree()
			undo = reverse("undo", swap.ID)
			checkTree(before)
			checkOwners(a, b)
			reverse("redo", undo)
			checkTree(after)
			checkOwners(b, a)
			ingest(true)
			checkTree(after)
			history(6)
		})
	}
}
