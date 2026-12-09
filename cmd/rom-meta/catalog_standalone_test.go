package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogmodel"
)

func TestMigrationStandaloneReviewCLI(t *testing.T) {
	const platform = "Philips - CD-i"
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", platform)
	keys := map[string]string{}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for i, subtitle := range []string{"First Steps", "Next Steps"} {
		folder := "Orbit (" + subtitle + ")"
		key := fmt.Sprintf("Orbit (Europe) (Disc %d) (%s)", i+1, subtitle)
		keys[folder] = key
		if err := os.MkdirAll(filepath.Join(dir, folder), 0755); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(dir, folder, "game.yaml"), fmt.Sprintf(`title: Orbit
default_release: %[1]q
releases:
  %[1]q:
    title: Orbit
    regions: [Europe]
    authority: {source: redump, entry_name: %[1]q}
sources:
  sample:
    matches: [{release: %[1]q}]
`, key))
		write(filepath.Join(dir, folder, "fingerprints.yaml"), fmt.Sprintf(`items:
  - release: %q
    file: {name: track.bin, size: 12, sha1: '%040x'}
`, key, i+1))
	}
	documents := func() [4]string {
		t.Helper()
		var docs [4]string
		for i, folder := range []string{"Orbit (First Steps)", "Orbit (Next Steps)"} {
			for j, name := range []string{"game.yaml", "fingerprints.yaml"} {
				b, err := os.ReadFile(filepath.Join(dir, folder, name))
				if err != nil {
					t.Fatal(err)
				}
				docs[2*i+j] = string(b)
			}
		}
		return docs
	}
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
	orig := documents()
	var auto catalogfold.MigrationReport
	run(&auto, "migrate", flag)
	if len(auto.Holds) != 2 || auto.Revision != "" || len(auto.Standalone) != 0 {
		t.Fatal(auto)
	}
	draft := run(nil, "inspect", "--preview-v2", flag, "--review-template")
	if strings.Count(draft, "confirmed: false") != 2 || strings.Count(draft, "standalone:") != 2 || strings.Contains(draft, " sets:") {
		t.Fatal(draft)
	}
	review := filepath.Join(t.TempDir(), "review.yaml")
	for n := 0; n < 2; n++ {
		write(review, strings.Replace(draft, "confirmed: false", "confirmed: true", n))
		var pending catalogfold.MigrationReport
		run(&pending, "migrate", flag, "--review", review)
		if len(pending.Holds) != 2-n || pending.Revision != "" || len(pending.Standalone) != n || pending.Published {
			t.Fatal(n, pending)
		}
	}
	confirmed := strings.ReplaceAll(draft, "confirmed: false", "confirmed: true")
	// A later failure in edition placement must retract the projected status.
	write(review, confirmed+"\neditions:\n  - {from: Orbit (First Steps), game: Orbit (First Steps), edition: base}\n")
	var preview []inspectedCard
	run(&preview, "inspect", "--preview-v2", "--review", review)
	if len(preview) != 2 {
		t.Fatal(preview)
	}
	for _, item := range preview {
		p := item.Preview
		if p == nil || len(p.Suggestions) != 1 {
			t.Fatal(item)
		}
		if item.Folder == "Orbit (First Steps)" {
			if p.Status != "held" || p.Suggestions[0].Status != "candidate" {
				t.Fatal(p)
			}
		} else if p.Status != "projected" || p.Suggestions[0].Status != "standalone" || p.Release != keys[item.Folder] || len(p.Discs) != 0 {
			t.Fatal(p)
		}
	}
	write(review, confirmed)
	var plan catalogfold.MigrationReport
	run(&plan, "migrate", "--review", review)
	if plan.Revision == "" || len(plan.Standalone) != 2 || len(plan.Assembled) != 0 || documents() != orig {
		t.Fatal(plan)
	}
	text := run(nil, "migrate", "--review", review)
	for _, d := range plan.Standalone {
		if keys[d.Card] != d.Name || d.Status != "standalone" || !strings.Contains(text, fmt.Sprintf("Planned standalone release %q / %q", d.Card, d.Name)) {
			t.Fatal(d, text)
		}
	}
	var applied catalogfold.MigrationReport
	run(&applied, "migrate", "--review", review, "--apply", "--revision", plan.Revision)
	if !applied.Published || len(applied.Standalone) != 2 || len(applied.Assembled) != 0 {
		t.Fatal(applied)
	}
	native := documents()
	cards, err := catalogmodel.ReadPlatform(dir)
	if err != nil || len(cards) != 2 {
		t.Fatal(cards, err)
	}
	for _, card := range cards {
		key := keys[card.Folder]
		if ed, r, ok := card.Default(); !ok || ed != "base" || r != key || card.Version != 2 || len(card.Game.Discs) != 0 {
			t.Fatal(card.Folder, ed, r)
		}
		rel := card.Game.Editions["base"].Releases[key]
		matches := card.Game.Sources["sample"].Matches
		if rel == nil || rel.DiscSet != nil || rel.Authority["entry_name"].Value != key {
			t.Fatal(rel)
		}
		want := catalogmodel.Target{Edition: "base", Release: key}
		if len(matches) != 1 || len(matches[0].Targets) != 1 || matches[0].Targets[0] != want {
			t.Fatal(matches)
		}
		if fp := card.Fingerprints.Items; len(fp) != 1 || fp[0].Disc != "" || fp[0].Edition != "base" || fp[0].Release != key {
			t.Fatal(fp)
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
			want = orig
		}
		if documents() != want {
			t.Fatalf("%s changed standalone documents", action)
		}
	}
}
