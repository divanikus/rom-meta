package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogmodel"
)

func TestMigrationSubtitleReviewCLI(t *testing.T) {
	const platform = "Sony - PlayStation"
	const title = "Orbit (Europe)"
	const east, west = title + " (Disc 1) (East)", title + " (Disc 2) (West)"
	root := t.TempDir()
	folder := filepath.Join(root, "platforms", platform, "Orbit")
	if err := os.MkdirAll(folder, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	documents := func() [2]string {
		t.Helper()
		var docs [2]string
		for i, name := range []string{"game.yaml", "fingerprints.yaml"} {
			b, err := os.ReadFile(filepath.Join(folder, name))
			if err != nil {
				t.Fatal(err)
			}
			docs[i] = string(b)
		}
		return docs
	}
	write(filepath.Join(folder, "game.yaml"), `title: Orbit
default_release: Orbit (Europe) (Disc 1) (East)
releases:
  Orbit (Europe) (Disc 1) (East):
    title: Orbit
    regions: [Europe]
    authority: {source: redump, entry_name: "Orbit (Europe) (Disc 1) (East)", serial: SLES-00530}
  Orbit (Europe) (Disc 2) (West):
    title: Orbit
    regions: [Europe]
    authority: {source: redump, entry_name: "Orbit (Europe) (Disc 2) (West)", serial: SLES-10530}
`)
	write(filepath.Join(folder, "fingerprints.yaml"), `items:
  - release: Orbit (Europe) (Disc 1) (East)
    file: {name: east.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}
  - release: Orbit (Europe) (Disc 2) (West)
    file: {name: west.bin, size: 12, sha1: '2222222222222222222222222222222222222222'}
`)
	original := documents()
	run := func(dst any, cmd string, args ...string) string {
		t.Helper()
		argv := append([]string{"catalog", cmd}, args...)
		if cmd != "history" {
			argv = append(argv, "--platform", platform)
		}
		if dst != nil {
			argv = append(argv, "--json")
		}
		code, out := commandOutput(t, append(argv, "--data-root", root)...)
		if code != 0 || dst != nil && json.Unmarshal([]byte(out), dst) != nil {
			t.Fatal(argv, code, out)
		}
		return out
	}
	const flag = "--assemble-disc-sets"
	var blocked catalogfold.MigrationReport
	run(&blocked, "migrate", flag)
	if len(blocked.Holds) == 0 || blocked.Revision != "" || len(blocked.Assembled) != 0 {
		t.Fatal(blocked)
	}
	review := filepath.Join(t.TempDir(), "review.yaml")
	var revision string
	for _, args := range [][]string{{"--preview-v2", "--review-template"}, {"--preview-v2", "--review-template", flag}} {
		draft := run(nil, "inspect", args...)
		if strings.Count(draft, "confirmed: false") != 1 {
			t.Fatal(draft)
		}
		write(review, draft)
		var pending catalogfold.MigrationReport
		run(&pending, "migrate", flag, "--review", review)
		if len(pending.Holds) == 0 || pending.Revision != "" {
			t.Fatal(pending)
		}
		write(review, strings.Replace(draft, "confirmed: false", "confirmed: true", 1))
		var plan catalogfold.MigrationReport
		run(&plan, "migrate", flag, "--review", review)
		if plan.Revision == "" || len(plan.Assembled) != 1 {
			t.Fatal(draft, plan)
		}
		set := plan.Assembled[0]
		if set.Name != title || set.Boot != nil || len(set.Members) != 2 || set.Members[0].Release != east || set.Members[1].Release != west {
			t.Fatal(set)
		}
		revision = plan.Revision
	}
	if documents() != original {
		t.Fatal("preview edited catalog documents")
	}
	var applied catalogfold.MigrationReport
	run(&applied, "migrate", flag, "--review", review, "--apply", "--revision", revision)
	if !applied.Published || applied.ID == "" {
		t.Fatal(applied)
	}
	native := documents()
	card, err := catalogmodel.Decode("Orbit", []byte(native[0]), []byte(native[1]))
	if err != nil {
		t.Fatal(err)
	}
	if ed, key, ok := card.Default(); !ok || ed != "base" || key != title || len(card.Game.Discs) != 2 || len(card.Fingerprints.Items) != 2 {
		t.Fatal(native)
	}
	for i, key := range []string{east, west} {
		if card.Game.Discs[key] == nil || card.Fingerprints.Items[i].Disc != key {
			t.Fatal("lost physical disc identity", key, native)
		}
	}
	if err := os.Remove(review); err != nil {
		t.Fatal(err)
	}
	id := applied.ID
	for _, action := range []string{"undo", "redo"} {
		var entry catalogfold.HistoryEntry
		run(&entry, "history", action, id)
		if !entry.Eligible || entry.Revision == "" {
			t.Fatal(entry)
		}
		var result catalogfold.ReverseResult
		run(&result, "history", action, id, "--apply", "--revision", entry.Revision)
		if !result.Published || result.Reverses != id {
			t.Fatal(result)
		}
		id = result.ID
		want := native
		if action == "undo" {
			want = original
		}
		if documents() != want {
			t.Fatalf("%s changed catalog documents", action)
		}
	}
}
