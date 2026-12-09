package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogmodel"
)

func TestMigrationSupplementReviewCLI(t *testing.T) {
	if code, out := commandOutput(t, "help", "catalog", "inspect"); code != 0 || !strings.Contains(out, "Matching the set requires both discs") {
		t.Fatal(code, out)
	}
	const platform = "Sony - PlayStation"
	const title = "Orbit (Japan)"
	const flag = "--assemble-disc-sets"
	keys := []string{title + " (Disc 1)", title + " (Disc 2) (Photo Album)"}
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
	game := "title: Orbit\ndefault_release: " + keys[0] + "\nreleases:\n"
	fp := "items:\n"
	for i, key := range keys {
		game += fmt.Sprintf("  %[1]q: {title: Orbit, regions: [Japan], authority: {source: redump, entry_name: %[1]q, serial: SLPS %05[2]d}}\n", key, 2045+i)
		fp += fmt.Sprintf("  - {release: %q, file: {name: track%d.bin, size: 12, sha1: '%040x'}}\n", key, i+1, i+1)
	}
	write(filepath.Join(folder, "game.yaml"), game)
	write(filepath.Join(folder, "fingerprints.yaml"), fp)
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
	draft := run(nil, "inspect", "--preview-v2", "--review-template")
	if draft != run(nil, "inspect", "--preview-v2", "--review-template", flag) || strings.Count(draft, "confirmed: false") != 1 || !strings.Contains(draft, "Possible companion disc") {
		t.Fatal(draft)
	}
	review := filepath.Join(t.TempDir(), "review.yaml")
	write(review, draft)
	for _, args := range [][]string{{flag}, {flag, "--review", review}} {
		var held catalogfold.MigrationReport
		run(&held, "migrate", args...)
		if len(held.Holds) != 1 || held.Revision != "" || held.Published || len(held.Assembled) != 0 {
			t.Fatal(held)
		}
	}
	write(review, strings.Replace(draft, "confirmed: false", "confirmed: true", 1))
	var plan catalogfold.MigrationReport
	run(&plan, "migrate", "--review", review)
	original := [2]string{game, fp}
	if plan.Revision == "" || len(plan.Assembled) != 1 || plan.Assembled[0].Name != title || plan.Assembled[0].Boot != nil || documents() != original {
		t.Fatal(plan)
	}
	// The same draft can explicitly mark the second position as a bundled extra.
	if plan.Assembled[0].Members[1].Optional {
		t.Fatal("draft inferred optionality")
	}
	optional := strings.Replace(draft, "confirmed: false", "confirmed: true", 1)
	header, _, ok := strings.Cut(optional, " sets:")
	if !ok {
		t.Fatal(optional)
	}
	optional = header + fmt.Sprintf(` sets:
        - name: %q
          expected_discs: 2
          discs:
            - {number: 1, disc: %q}
            - {number: 2, disc: %q, optional: true}
`, title, keys[0], keys[1])
	write(review, optional)
	var revised catalogfold.MigrationReport
	run(&revised, "migrate", "--review", review)
	if revised.Revision == "" || revised.Revision == plan.Revision || len(revised.Assembled) != 1 || !revised.Assembled[0].Members[1].Optional {
		t.Fatal(revised)
	}
	for _, args := range [][]string{{"migrate", "--review", review}, {"inspect", "--preview-v2", "--review", review}} {
		if out := run(nil, args[0], args[1:]...); !strings.Contains(out, fmt.Sprintf("Slot 2  %q (optional)", keys[1])) {
			t.Fatal(out)
		}
	}
	var applied catalogfold.MigrationReport
	run(&applied, "migrate", "--review", review, "--apply", "--revision", revised.Revision)
	if !applied.Published || applied.ID == "" {
		t.Fatal(applied)
	}
	native := documents()
	c, err := catalogmodel.Decode("Orbit", []byte(native[0]), []byte(native[1]))
	if err != nil {
		t.Fatal(err)
	}
	if ed, key, ok := c.Default(); !ok || ed != "base" || key != title || len(c.Game.Discs) != 2 || len(c.Fingerprints.Items) != 2 {
		t.Fatal(native)
	}
	set := c.Game.Editions["base"].Releases[title].DiscSet
	if set == nil || set.Boot != nil || len(set.Discs) != 2 {
		t.Fatal(set)
	}
	for i, key := range keys {
		slot := set.Discs[i]
		if slot.Optional != (i == 1) || slot.Number != i+1 || slot.Label != strconv.Itoa(i+1) || slot.Disc != key || c.Game.Discs[key] == nil || c.Fingerprints.Items[i].Disc != key {
			t.Fatal(key, slot, native)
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
