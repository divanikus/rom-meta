package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogmodel"
)

func TestMigrationAlternativePressingCLI(t *testing.T) {
	const platform = "Sega - Mega CD & Sega CD"
	const title = "Orbit (USA)"
	const one, two = title + " (Disc 1)", title + " (Disc 2)"
	const alt = one + " (Alt)"
	const flag = "--assemble-disc-sets"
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
	keys := []string{one, two, alt}
	game := "title: Orbit\ndefault_release: " + one + "\nreleases:\n"
	fp := "items:\n"
	for i, key := range keys {
		game += fmt.Sprintf("  %[1]q: {title: Orbit, regions: [USA], authority: {source: redump, entry_name: %[1]q, serial: T-12345}}\n", key)
		fp += fmt.Sprintf("  - release: %q\n    file: {name: track%d.bin, size: 12, sha1: '%040x'}\n", key, i, i+1)
	}
	game += `disc_sets:
  Orbit (USA):
    boot: 2
    discs:
      - {number: 1, preferred: Orbit (USA) (Disc 1)}
      - {number: 2, preferred: Orbit (USA) (Disc 2)}
sources:
  sample:
    matches: [{release: Orbit (USA) (Disc 1) (Alt)}]
`
	write(filepath.Join(folder, "game.yaml"), game)
	write(filepath.Join(folder, "fingerprints.yaml"), fp)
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
	draft := run(nil, "inspect", "--preview-v2", flag, "--review-template")
	if strings.Count(draft, "confirmed: false") != 1 || !strings.Contains(draft, "add_alternatives:") || !strings.Contains(draft, alt) || strings.Contains(draft, " sets:") {
		t.Fatal(draft)
	}
	review := filepath.Join(t.TempDir(), "review.yaml")
	write(review, draft)
	for _, args := range [][]string{{flag}, {flag, "--review", review}} {
		var blocked catalogfold.MigrationReport
		run(&blocked, "migrate", args...)
		if len(blocked.Holds) != 1 || blocked.Revision != "" || len(blocked.AddedAlternatives) != 0 || blocked.Published {
			t.Fatal(blocked)
		}
	}
	confirmed := strings.Replace(draft, "confirmed: false", "confirmed: true", 1)
	// A failed edition placement must retract the provisional extension.
	write(review, confirmed+"\neditions: [{from: Orbit, game: Orbit, edition: base}]\n")
	var preview []inspectedCard
	run(&preview, "inspect", "--preview-v2", "--review", review)
	if len(preview) != 1 || preview[0].Preview == nil {
		t.Fatal(preview)
	}
	if p := preview[0].Preview; p.Status != "held" || len(p.Suggestions) != 1 || p.Suggestions[0].Status != "candidate" {
		t.Fatal(p)
	}
	write(review, confirmed)
	var plan catalogfold.MigrationReport
	run(&plan, "migrate", "--review", review)
	if plan.Revision == "" || len(plan.AddedAlternatives) != 1 || len(plan.Assembled)+len(plan.Standalone) != 0 {
		t.Fatal(plan)
	}
	d := plan.AddedAlternatives[0]
	if d.Name != title || d.Status != "extended" || len(d.Members) != 1 || d.Members[0].Slot != 1 || d.Members[0].Release != one || !slices.Equal(d.Members[0].Alternatives, []string{alt}) {
		t.Fatal(d)
	}
	for _, out := range []string{run(nil, "migrate", "--review", review), run(nil, "inspect", "--preview-v2", "--review", review)} {
		if !strings.Contains(out, fmt.Sprintf("Slot 1  preferred %q", one)) || !strings.Contains(out, fmt.Sprintf("Alternative %q", alt)) {
			t.Fatal(out)
		}
	}
	if documents() != original {
		t.Fatal("preview edited catalog documents")
	}
	var applied catalogfold.MigrationReport
	run(&applied, "migrate", "--review", review, "--apply", "--revision", plan.Revision)
	if !applied.Published || len(applied.AddedAlternatives) != 1 || len(applied.Assembled)+len(applied.Standalone) != 0 {
		t.Fatal(applied)
	}
	native := documents()
	card, err := catalogmodel.Decode("Orbit", []byte(native[0]), []byte(native[1]))
	if err != nil {
		t.Fatal(err)
	}
	if ed, key, ok := card.Default(); !ok || ed != "base" || key != title || len(card.Game.Editions) != 1 || len(card.Game.Editions[ed].Releases) != 1 || len(card.Game.Discs) != 3 || len(card.Fingerprints.Items) != 3 {
		t.Fatal(native)
	}
	set := card.Game.Editions["base"].Releases[title].DiscSet
	if set == nil || set.Boot == nil || *set.Boot != 2 || len(set.Discs) != 2 || set.Discs[0].Disc != one || !slices.Equal(set.Discs[0].Alternatives, []string{alt}) || set.Discs[1].Disc != two || len(set.Discs[1].Alternatives) != 0 {
		t.Fatal(set)
	}
	for i, key := range keys {
		if card.Game.Discs[key] == nil || card.Game.Discs[key].Hold != "" || card.Fingerprints.Items[i].Disc != key {
			t.Fatal(key, native)
		}
	}
	if m := card.Game.Sources["sample"].Matches; len(m) != 1 || !slices.Equal(m[0].Targets, []catalogmodel.Target{{Disc: alt}}) {
		t.Fatal(m)
	}
	if err := os.Remove(review); err != nil {
		t.Fatal(err)
	}
	var repeat catalogfold.MigrationReport
	run(&repeat, "migrate", flag)
	if !repeat.Noop || repeat.Published || documents() != native {
		t.Fatal(repeat)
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
