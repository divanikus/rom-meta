package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
)

func TestMigrationReviewTemplateCLISelection(t *testing.T) {
	for _, extra := range [][]string{
		nil, {"--preview-v2", "--json"}, {"--preview-v2", "--review", "review.yaml"},
		{"--preview-v2", "--profile", "export.yaml"},
	} {
		args := []string{"catalog", "inspect", "--platform", "Console", "--review-template"}
		if code, out := commandOutput(t, append(args, extra...)...); code != 2 || !strings.Contains(out, "--review-template") {
			t.Fatal(extra, code, out)
		}
	}
	for _, args := range [][]string{{"help", "catalog"}, {"help", "catalog", "inspect"}, {"help", "catalog", "migrate"}} {
		if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, "--review-template") {
			t.Fatal(args, code, out)
		}
	}
}

func TestMigrationReviewTemplateCLIRoundTrip(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(root, "platforms", "Console", "Orbit")
	if err := os.MkdirAll(card, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	game := filepath.Join(card, "game.yaml")
	readGame := func() string {
		t.Helper()
		b, err := os.ReadFile(game)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const original = `title: Orbit
default_release: Orbit (USA) (Disc 1) (Beta)
releases:
  Orbit (USA) (Disc 1) (Beta):
    regions: [USA]
    authority: {source: redump, entry_name: "Orbit (USA) (Disc 1) (Beta)"}
  Orbit (USA) (Disc 2) (Beta):
    regions: [USA]
    authority: {source: redump, entry_name: "Orbit (USA) (Disc 2) (Beta)"}
`
	write(game, original)
	write(filepath.Join(card, "fingerprints.yaml"), `items:
  - release: Orbit (USA) (Disc 1) (Beta)
    file: {name: one.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}
  - release: Orbit (USA) (Disc 2) (Beta)
    file: {name: two.bin, size: 12, sha1: '2222222222222222222222222222222222222222'}
`)
	run := func(cmd string, args ...string) string {
		t.Helper()
		argv := []string{"catalog", cmd}
		argv = append(argv, args...)
		if cmd != "history" {
			argv = append(argv, "--platform", "Console")
		}
		code, out := commandOutput(t, append(argv, "--data-root", root)...)
		if code != 0 {
			t.Fatal(args, code, out)
		}
		return out
	}
	draft := run("inspect", "--preview-v2", "--assemble-disc-sets", "--review-template")
	if strings.Count(draft, "confirmed: false") != 1 || !strings.Contains(draft, "Orbit (USA) (Disc 2) (Beta)") {
		t.Fatal(draft)
	}
	review := filepath.Join(t.TempDir(), "review.yaml")
	write(review, draft)
	var pending catalogfold.MigrationReport
	if out := run("migrate", "--assemble-disc-sets", "--review", review, "--json"); json.Unmarshal([]byte(out), &pending) != nil || len(pending.Holds) == 0 || pending.Revision != "" || len(pending.Assembled) > 0 {
		t.Fatal(out)
	}
	var stillPending catalogfold.MigrationReport
	if out := run("migrate", "--assemble-disc-sets", "--defer-disc-review", "--review", review, "--json"); json.Unmarshal([]byte(out), &stillPending) != nil || len(stillPending.Holds) == 0 || stillPending.Revision != "" || len(stillPending.Deferred) != 0 {
		t.Fatal(out)
	}
	write(review, strings.Replace(draft, "confirmed: false", "confirmed: true", 1))
	// Explicit membership also works without the automatic assembly flag.
	var rows []inspectedCard
	if out := run("inspect", "--preview-v2", "--review", review, "--json"); json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 1 || rows[0].Preview == nil || rows[0].Preview.Status != "projected" || rows[0].Preview.Release != "Orbit (USA) (Beta)" {
		t.Fatal(out)
	}
	var plan catalogfold.MigrationReport
	if out := run("migrate", "--review", review, "--json"); json.Unmarshal([]byte(out), &plan) != nil || plan.Revision == "" || len(plan.Assembled) != 1 || plan.Assembled[0].Name != rows[0].Preview.Release {
		t.Fatal(out)
	}
	if readGame() != original {
		t.Fatal("preview edited source")
	}
	var result catalogfold.MigrationReport
	if out := run("migrate", "--review", review, "--apply", "--revision", plan.Revision, "--json"); json.Unmarshal([]byte(out), &result) != nil || !result.Published || result.ID == "" {
		t.Fatal(out)
	}
	native := readGame()
	if err := os.Remove(review); err != nil {
		t.Fatal(err)
	}
	id := result.ID
	for _, action := range []string{"undo", "redo"} {
		var entry catalogfold.HistoryEntry
		if out := run("history", action, id, "--json"); json.Unmarshal([]byte(out), &entry) != nil || !entry.Eligible || entry.Revision == "" {
			t.Fatal(out)
		}
		var reversed catalogfold.ReverseResult
		if out := run("history", action, id, "--apply", "--revision", entry.Revision, "--json"); json.Unmarshal([]byte(out), &reversed) != nil || !reversed.Published || reversed.Reverses != id {
			t.Fatal(out)
		}
		id = reversed.ID
		want := native
		if action == "undo" {
			want = original
		}
		if readGame() != want {
			t.Fatalf("%s changed game bytes", action)
		}
	}
}
