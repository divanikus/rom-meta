package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogtxn"
)

func TestCatalogMigrateCLISelection(t *testing.T) {
	root := t.TempDir()
	args := []string{"catalog", "migrate", "--data-root", root}
	for _, tc := range [][]string{
		nil, {"--platform", ".."}, {"--platform", "Console", "extra"}, {"--platform", "Console", "--apply"},
		{"--platform", "Console", "--revision", "x"}, {"--platform", "Console", "--apply", "--revision="},
		{"--platform", "Console", "--apply", "--revision", "first", "--revision", "last"},
		{"--platform", "Console", "--platform", "Other"}, {"--platform", "Console", "--review="},
		{"--recover", "example", "--platform", "Console"}, {"--recover", "example", "--review", "review.yaml"},
		{"--recover", "example", "--apply"}, {"--recover", "example", "--revision", "x"},
		{"--recover", "../outside"}, {"--recover", "missing"}, {"--platform", "Console", "--data-root", root},
	} {
		if code, out := commandOutput(t, append(args, tc...)...); code != 2 {
			t.Fatalf("%q: code %d, output %s", tc, code, out)
		}
	}
	if code, out := commandOutput(t, "help", "catalog", "migrate"); code != 0 || !strings.Contains(out, "--recover") || !strings.Contains(out, "--apply --revision") {
		t.Fatal(code, out)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatal("invalid options mutated the root", files, err)
	}
}

func TestCatalogMigrateCLIHeld(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(root, "platforms", "Console", "Orbit")
	if err := os.MkdirAll(card, 0755); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(card, "game.yaml")
	const original = "title: Orbit\ndefault_release: missing\nreleases: {retail: {}}\n"
	if err := os.WriteFile(game, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	args := []string{"catalog", "migrate", "--data-root", root, "--platform", "Console"}
	var plan catalogfold.MigrationReport
	if code, out := commandOutput(t, append(args, "--json")...); code != 0 || json.Unmarshal([]byte(out), &plan) != nil || len(plan.Holds) == 0 || plan.Revision != "" || plan.Published {
		t.Fatal(code, out)
	}
	if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, "Migration held") || strings.Contains(out, "--apply --revision") {
		t.Fatal(code, out)
	}
	if code, out := commandOutput(t, append(args, "--apply", "--revision", "stale")...); code != 2 {
		t.Fatal(code, out)
	}
	if got, err := os.ReadFile(game); err != nil || string(got) != original {
		t.Fatal(string(got), err)
	}
}

// Exercise the CLI with fresh command state, including history reads across restarts.
func TestCatalogMigrateCLIReversal(t *testing.T) {
	if os.Getenv("ROMMETA_TEST_MIGRATION_SUBPROCESS") == "1" {
		os.Args = append([]string{"rom-meta"}, os.Args[3:]...)
		os.Exit(runCommand())
	}
	root := t.TempDir()
	card := filepath.Join(root, "platforms", "Console", "_Example")
	if err := os.MkdirAll(card, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(card, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const game = "# owner note\r\ntitle: Example\r\ndefault_release: expanded\r\nreleases: {retail: {}, expanded: {}}\r\n"
	const fp = "items: [{release: expanded, file: {name: sample.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}}]\n"
	const decisions = "platform: Console\neditions: [{from: _Example, game: _Example, edition: plus, releases: [expanded]}]\n"
	write(filepath.Join(card, "game.yaml"), game)
	write(filepath.Join(card, "fingerprints.yaml"), fp)
	review := filepath.Join(t.TempDir(), "review.yaml")
	write(review, decisions)
	run := func(want int, args ...string) []byte {
		t.Helper()
		argv := append([]string{"-test.run=^TestCatalogMigrateCLIReversal$", "--", "catalog"}, args...)
		cmd := exec.Command(os.Args[0], append(argv, "--data-root", root, "--json")...)
		cmd.Env = append(os.Environ(), "ROMMETA_TEST_MIGRATION_SUBPROCESS=1")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || want == 0 && !json.Valid(out) {
			t.Fatalf("%q: expected exit %d, got %v, stdout %s, stderr %s", args, want, err, out, stderr.String())
		}
		return out
	}
	migrate := []string{"migrate", "--platform", "Console", "--review", review}
	var preview catalogfold.MigrationReport
	if out := run(0, migrate...); json.Unmarshal(out, &preview) != nil || preview.Revision == "" || preview.Published || preview.Converted != 1 || preview.Cost.NewBytes == 0 {
		t.Fatalf("invalid preview %s", out)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 1 || files[0].Name() != "platforms" {
		t.Fatal(files, err)
	}
	if files, err := os.ReadDir(filepath.Dir(card)); err != nil || len(files) != 1 || files[0].Name() != "_Example" {
		t.Fatal(files, err)
	}
	apply := append(migrate, "--apply", "--revision", preview.Revision)
	write(review, strings.ReplaceAll(decisions, "plus", "alternative"))
	run(2, apply...)
	if string(read("game.yaml")) != game || string(read("fingerprints.yaml")) != fp {
		t.Fatal("stale confirmation changed input")
	}
	write(review, decisions)
	var done catalogfold.MigrationReport
	if out := run(0, apply...); json.Unmarshal(out, &done) != nil || !done.Published || done.ID == "" {
		t.Fatalf("publish %s", out)
	}
	v2game, v2fp := read("game.yaml"), read("fingerprints.yaml")
	c, err := catalogmodel.Decode("_Example", v2game, v2fp)
	if err != nil || c.Version != 2 || c.Game.DefaultEdition != "plus" || len(c.Fingerprints.Items) != 1 || c.Fingerprints.Items[0].Edition != "plus" {
		t.Fatal(string(v2game), string(v2fp), err)
	}
	var repeated catalogfold.MigrationReport
	if out := run(0, "migrate", "--platform", "Console"); json.Unmarshal(out, &repeated) != nil || !repeated.Noop || repeated.Published || repeated.ID != "" {
		t.Fatalf("expected no changes %s", out)
	}
	reverse := func(action, id string) string {
		t.Helper()
		var plan catalogfold.HistoryEntry
		if out := run(0, "history", action, id); json.Unmarshal(out, &plan) != nil || !plan.Eligible || plan.Revision == "" {
			t.Fatalf("%s preview %s", action, out)
		}
		var result catalogfold.ReverseResult
		if out := run(0, "history", action, id, "--apply", "--revision", plan.Revision); json.Unmarshal(out, &result) != nil || !result.Published || result.ID == "" || result.Reverses != id {
			t.Fatalf("%s apply %s", action, out)
		}
		return result.ID
	}
	undo := reverse("undo", done.ID)
	if string(read("game.yaml")) != game || string(read("fingerprints.yaml")) != fp {
		t.Fatal("undo changed the original bytes")
	}
	reverse("redo", undo)
	if !bytes.Equal(read("game.yaml"), v2game) || !bytes.Equal(read("fingerprints.yaml"), v2fp) {
		t.Fatal("redo changed the migrated bytes")
	}
	var history []catalogfold.HistoryEntry
	if out := run(0, "history"); json.Unmarshal(out, &history) != nil || len(history) != 3 {
		t.Fatalf("transaction count %s", out)
	}
}

// Interrupt a prepared platform swap between its two renames. Use the actual
// journal writer so the CLI must verify both the original and the stage.
func TestCatalogMigrateCLIRecovery(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, ".rommeta", "fold-sample")
	live := filepath.Join(root, "platforms", "Console")
	backup := filepath.Join(root, "backups", "Console.fold-backup-sample")
	if err := os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
		t.Fatal(err)
	}
	tree := func(base, game string) catalogtxn.Tree {
		t.Helper()
		dir := filepath.Join(base, "platforms", "Console")
		if err := os.MkdirAll(filepath.Join(dir, "Orbit"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "Orbit", "game.yaml"), []byte(game), 0644); err != nil {
			t.Fatal(err)
		}
		v, err := catalogtxn.InspectPayload(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	const original = "title: Orbit\nreleases: {retail: {}}\n"
	before := tree(root, original)
	after := tree(stage, "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {retail: {}}}}\n")
	c := catalogtxn.ChangeSet{
		ID: catalogtxn.NewID(), ParentID: catalogtxn.NewID(), Origin: "cli", Platform: "Console",
		ExpectedRevision: before.Revision, BeforeSchema: 1, CatalogSchema: 2, Files: before.Diff(after),
		Actions: []catalogtxn.Action{{Kind: "migrate", Inputs: []string{"Orbit"}, Targets: []string{"Orbit"}}},
	}
	if _, err := cataloghistory.Prepare(t.Context(), root, stage, backup, false, c, before, after); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(live, backup); err != nil {
		t.Fatal(err)
	}
	args := []string{"catalog", "migrate", "--data-root", root, "--recover", c.ID, "--json"}
	if code, out := commandOutput(t, "catalog", "history", "--data-root", root); code != 0 || !strings.Contains(out, "v1 -> v2") || !strings.Contains(out, "catalog migrate --recover "+c.ID) {
		t.Fatal(code, out)
	}
	var preview, result cataloghistory.MigrationRecovery
	if code, out := commandOutput(t, args...); code != 0 || json.Unmarshal([]byte(out), &preview) != nil || preview.Revision == "" || preview.Applied || preview.Action != "restore" || preview.State != "recovery_required" {
		t.Fatal(code, out)
	}
	if code, out := commandOutput(t, append(args, "--apply", "--revision", "stale")...); code != 2 {
		t.Fatal(code, out)
	}
	if _, err := os.Stat(live); !os.IsNotExist(err) {
		t.Fatal("recovered without confirmation", err)
	}
	if code, out := commandOutput(t, append(args, "--apply", "--revision", preview.Revision)...); code != 0 || json.Unmarshal([]byte(out), &result) != nil || !result.Applied || result.ID != c.ID || result.Action != "restore" {
		t.Fatal(code, out)
	}
	if data, err := os.ReadFile(filepath.Join(live, "Orbit", "game.yaml")); err != nil || string(data) != original {
		t.Fatal(string(data), err)
	}
	if code, out := commandOutput(t, args...); code != 2 {
		t.Fatal("recovered twice", code, out)
	}
}
