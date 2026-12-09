package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
)

func TestCatalogHistoryCommandIsReadOnly(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		extra []string
		code  int
		want  string
	}{
		{nil, 0, "No local transaction history."},
		{[]string{"--json"}, 0, "[]"},
		{[]string{"--apply"}, 2, "flag provided but not defined"},
		{[]string{"undo"}, 2, "expected catalog history"},
		{[]string{"--help"}, 0, "Inspect local transaction status"},
	} {
		args := append([]string{"catalog", "history", "--data-root", root}, tc.extra...)
		code, output := commandOutput(t, args...)
		if code != tc.code || !strings.Contains(output, tc.want) {
			t.Fatalf("%v: code %d, output %q", args, code, output)
		}
		files, err := os.ReadDir(root)
		if err != nil || len(files) != 0 {
			t.Fatalf("inspection mutated catalog: %v %v", files, err)
		}
	}
}

func TestCatalogHistoryCLIApplyAndInspect(t *testing.T) {
	for _, op := range []string{"fold", "split"} {
		t.Run(op, func(t *testing.T) {
			root := t.TempDir()
			platform := filepath.Join(root, "platforms", "Console")
			write := func(folder, file, body string) {
				d := filepath.Join(platform, folder)
				if err := os.MkdirAll(d, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(d, file), []byte(body), 0644); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"catalog", op, "--data-root", root, "--history"}
			if op == "fold" {
				for _, folder := range []string{"Example USA", "Example Japan"} {
					write(folder, "game.yaml", "title: Example\nreleases:\n  "+folder+": {}\nsources:\n  launchbox:\n    matches:\n      - database_id: '123'\n        title: Example\n")
					write(folder, "fingerprints.yaml", "items: []\n")
				}
			} else {
				game := "title: Example\nreleases:\n  Example: {}\n  Example Demo: {}\n"
				fp := "items: []\n"
				write("Example", "game.yaml", game)
				write("Example", "fingerprints.yaml", fp)
				hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
				plan := catalogfold.SplitPlan{Version: 1, Platform: "Console", Groups: []catalogfold.SplitGroup{
					{Folder: "Example", GameSHA256: hash(game), FingerprintsSHA256: hash(fp), Reason: "Separate the demo", Parts: []catalogfold.SplitPart{
						{Folder: "Example", Title: "Example", ContentKey: "retail", Releases: []string{"Example"}},
						{Folder: "Example Demo", Title: "Example Demo", ContentKey: "demo", Releases: []string{"Example Demo"}},
					}},
				}}
				data, err := json.Marshal(plan)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(root, "plan.json")
				if err := os.WriteFile(path, data, 0644); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--review-plan", path)
			}
			if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, "Local history (Console)") || !strings.Contains(out, "peak bytes") || strings.Contains(out, "History transaction") {
				t.Fatalf("preview failed: %d %s", code, out)
			}
			if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); !os.IsNotExist(err) {
				t.Fatal("preview created history", err)
			}
			code, out := commandOutput(t, append(args, "--apply")...)
			if code != 0 || !strings.Contains(out, "History transaction") {
				t.Fatalf("apply failed: %d %s", code, out)
			}
			var id string
			for range 2 {
				statusCode, b := commandOutput(t, "catalog", "history", "--data-root", root, "--json")
				var rows []cataloghistory.Status
				if err := json.Unmarshal([]byte(b), &rows); err != nil || statusCode != 0 || len(rows) != 1 || rows[0].ID == "" || rows[0].State != "committed" || rows[0].Platform != "Console" || !strings.Contains(out, rows[0].ID) {
					t.Fatalf("inspect failed: %d %s %v, apply: %s", statusCode, b, err, out)
				}
				id = rows[0].ID
			}
			checkHistoryReversalCLI(t, root, id)
		})
	}
}

func checkHistoryReversalCLI(t *testing.T, root, id string) {
	t.Helper()
	run := func(want int, args ...string) string {
		t.Helper()
		command := append([]string{"catalog", "history"}, args...)
		code, out := commandOutput(t, append(command, "--data-root", root)...)
		if code != want {
			t.Fatalf("history %v: exit %d, want %d: %s", args, code, want, out)
		}
		return out
	}
	list := func(n int, args ...string) []catalogfold.HistoryEntry {
		t.Helper()
		out := run(0, append(args, "--json")...)
		var rows []catalogfold.HistoryEntry
		if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != n {
			t.Fatalf("expected %d transactions: %v %s", n, err, out)
		}
		return rows
	}
	entry := list(1, "--platform", "console", "--card", "EXAM")[0]
	if entry.ID != id || entry.Origin != "cli" || entry.OperationID == "" || !entry.Eligible || entry.Action != "undo" {
		t.Fatalf("entry: %+v", entry)
	}
	list(0, "list", "--card", "missing")
	list(0, "--platform", "other")
	if got := run(0, "show", id); !strings.Contains(got, "game.yaml") || !strings.Contains(got, entry.OperationID) {
		t.Fatal(got)
	}
	if got := run(0, "diff", id); !strings.Contains(got, " -> ") || !strings.Contains(got, "game.yaml") {
		t.Fatal(got)
	}
	var preview catalogfold.HistoryEntry
	if out := run(0, "undo", id, "--json"); json.Unmarshal([]byte(out), &preview) != nil || !preview.Eligible || preview.Revision == "" || len(preview.Files) == 0 {
		t.Fatal(out)
	}
	file := preview.Files[0]
	if got := run(0, "undo", id); !strings.Contains(got, file.After+" -> "+file.Before) || !strings.Contains(got, preview.Revision) {
		t.Fatal(got)
	}
	run(2, "redo", id, "--apply")
	run(2, "undo", id, "--apply", "--revision", "stale")
	run(2, "undo", id, "--apply", "--revision=")
	run(2, "undo", id, "--keep-backup")
	run(2, "diff", id, "--apply")
	list(1)
	var result catalogfold.ReverseResult
	out := run(0, "undo", id, "--apply", "--keep-backup", "--revision", preview.Revision, "--json")
	if err := json.Unmarshal([]byte(out), &result); err != nil || !result.Published || result.ID == "" || result.Reverses != id || result.Action != "undo" || result.Backup == "" {
		t.Fatalf("undo result: %v %s", err, out)
	}
	run(2, "undo", id, "--apply")
	run(2, "undo", result.ID, "--apply")
	if out := run(0, "redo", result.ID); !strings.Contains(out, "Preview redo") {
		t.Fatal(out)
	}
	list(2)
	if out := run(0, "redo", result.ID, "--apply"); !strings.Contains(out, "Published redo") {
		t.Fatal(out)
	}
	run(2, "redo", result.ID, "--apply")
	rows := list(3)
	if rows[0].Kind != "redo" || rows[0].Reverses != result.ID || !rows[0].Eligible || rows[0].Action != "undo" {
		t.Fatalf("redo entry: %+v", rows[0])
	}
	// Editing a published card after preview must invalidate the confirmation.
	var last catalogfold.HistoryEntry
	if out := run(0, "undo", rows[0].ID, "--json"); json.Unmarshal([]byte(out), &last) != nil || !last.Eligible || last.Revision == "" {
		t.Fatal(out)
	}
	for _, file := range last.Files {
		if !strings.HasSuffix(file.Path, "/game.yaml") || file.After == "absent" {
			continue
		}
		path := filepath.Join(root, "platforms", "Console", filepath.FromSlash(file.Path))
		const manual = "title: User edit\n"
		if err := os.WriteFile(path, []byte(manual), 0644); err != nil {
			t.Fatal(err)
		}
		run(2, "undo", last.ID, "--apply", "--revision", last.Revision)
		held := list(3)[0]
		if held.Eligible || !strings.Contains(filepath.ToSlash(held.Hold), file.Path) {
			t.Fatalf("missing path in hold: %+v", held)
		}
		var heldPreview catalogfold.HistoryEntry
		if out := run(0, "undo", last.ID, "--json"); json.Unmarshal([]byte(out), &heldPreview) != nil || heldPreview.Eligible || heldPreview.Revision != "" || heldPreview.Hold != held.Hold {
			t.Fatalf("invalid held preview: %s", out)
		}
		if out := run(0, "undo", last.ID); !strings.Contains(out, held.Hold) || strings.Contains(out, "--apply") {
			t.Fatalf("held preview offers write or misses conflict: %s", out)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != manual {
			t.Fatalf("manual edit lost: %v %s", err, b)
		}
		return
	}
	t.Fatal("no published game.yaml to edit")
}
