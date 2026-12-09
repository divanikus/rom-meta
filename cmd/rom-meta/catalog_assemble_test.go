package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
)

func TestAssembleDiscSetsCLISelection(t *testing.T) {
	for _, args := range [][]string{{"catalog", "inspect", "--platform", "Example"}, {"catalog", "migrate", "--recover", "example"}} {
		if code, out := commandOutput(t, append(args, "--assemble-disc-sets")...); code != 2 || !strings.Contains(out, "--assemble-disc-sets") {
			t.Fatal(args, code, out)
		}
	}
	for _, args := range [][]string{{"help", "catalog"}, {"help", "catalog", "inspect"}, {"help", "catalog", "migrate"}} {
		if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, "--assemble-disc-sets") {
			t.Fatal(args, code, out)
		}
	}
}

func TestDeferDiscReviewCLISelection(t *testing.T) {
	const deferFlag = "--defer-disc-review"
	for _, args := range [][]string{
		{"catalog", "inspect", "--platform", "Example"},
		{"catalog", "inspect", "--platform", "Example", "--preview-v2", "--review-template"},
		{"catalog", "migrate", "--recover", "example"},
	} {
		if code, out := commandOutput(t, append(args, deferFlag)...); code != 2 || !strings.Contains(out, deferFlag) {
			t.Fatal(args, code, out)
		}
	}
	for _, args := range [][]string{{"help", "catalog"}, {"help", "catalog", "inspect"}, {"help", "catalog", "migrate"}} {
		if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, deferFlag) {
			t.Fatal(args, code, out)
		}
	}
}

func TestAssembleDiscSetsCLIPreviewAndPublish(t *testing.T) {
	const game = `title: Orbit
default_release: Orbit (USA) (Disc 1)
releases:
  Orbit (USA) (Disc 1):
    regions: [USA]
    authority: {source: redump, entry_name: "Orbit (USA) (Disc 1)"}
  Orbit (USA) (Disc 2):
    regions: [USA]
    authority: {source: redump, entry_name: "Orbit (USA) (Disc 2)"}
`
	const fp = `items:
  - release: Orbit (USA) (Disc 1)
    file: {name: one.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}
  - release: Orbit (USA) (Disc 2)
    file: {name: two.bin, size: 12, sha1: '2222222222222222222222222222222222222222'}
`
	for _, held := range []bool{false, true} {
		t.Run(map[bool]string{true: "held", false: "publish"}[held], func(t *testing.T) {
			root := t.TempDir()
			platform := filepath.Join(root, "platforms", "Console")
			write := func(rel, data string) {
				t.Helper()
				path := filepath.Join(platform, rel)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write("Orbit/game.yaml", game)
			write("Orbit/fingerprints.yaml", fp)
			if held {
				write("Unresolved/game.yaml", "title: Unresolved\ndefault_release: Unresolved (Disc 2)\nreleases: {'Unresolved (Disc 2)': {}}\n")
			}
			run := func(command string, args ...string) string {
				t.Helper()
				argv := []string{"catalog", command, "--data-root", root, "--platform", "Console"}
				code, out := commandOutput(t, append(argv, args...)...)
				if code != 0 {
					t.Fatal(code, out)
				}
				return out
			}
			inspect := func(args ...string) map[string]inspectedCard {
				t.Helper()
				var rows []inspectedCard
				out := run("inspect", append(args, "--preview-v2", "--json")...)
				if err := json.Unmarshal([]byte(out), &rows); err != nil {
					t.Fatal(err, out)
				}
				cards := map[string]inspectedCard{}
				for _, r := range rows {
					cards[r.Folder] = r
				}
				return cards
			}
			const flag = "--assemble-disc-sets"
			if r := inspect()["Orbit"].Preview; r == nil || r.Status != "held" || len(r.Suggestions) != 1 || r.Suggestions[0].Status != "candidate" {
				t.Fatal(r)
			}
			cards := inspect(flag)
			src := cards["Orbit"]
			r := src.Preview
			if src.DiscSets != 0 || src.Version != 1 || len(src.Holds) == 0 {
				t.Fatal("inspection must describe the unmodified v1 source", src)
			}
			if r == nil || r.Status != "projected" || r.Release != "Orbit (USA)" ||
				len(r.Suggestions) != 1 || r.Suggestions[0].Status != "assembled" || r.Suggestions[0].Platform != "Console" {
				t.Fatal(src, r)
			}
			if held {
				b := cards["Unresolved"].Preview
				if b == nil || b.Status != "held" || b.Reason == "" || len(b.Suggestions) != 1 || b.Suggestions[0].Status != "held" {
					t.Fatal(b)
				}
			}
			var blocked catalogfold.MigrationReport
			if out := run("migrate", "--json"); json.Unmarshal([]byte(out), &blocked) != nil || len(blocked.Holds) == 0 || len(blocked.Assembled) != 0 || blocked.Revision != "" {
				t.Fatal(out)
			}
			var plan catalogfold.MigrationReport
			if out := run("migrate", flag, "--json"); json.Unmarshal([]byte(out), &plan) != nil || plan.Published || len(plan.Assembled) != 1 || !strings.Contains(out, `"assembled_disc_sets"`) || (len(plan.Holds) > 0) != held || (plan.Revision == "") != held {
				t.Fatal(out)
			}
			if d := plan.Assembled[0]; d.Card != "Orbit" || d.Name != "Orbit (USA)" || len(d.Members) != 2 || d.Members[1].Slot != 2 || d.Members[1].Release != "Orbit (USA) (Disc 2)" {
				t.Fatal(d)
			}
			if out := run("migrate", flag); !strings.Contains(out, `Planned disc set "Orbit" / "Orbit (USA)"`) || !strings.Contains(out, `Slot 2  "Orbit (USA) (Disc 2)"`) || strings.Contains(out, "Migration held") != held {
				t.Fatal(out)
			}
			if b, err := os.ReadFile(filepath.Join(platform, "Orbit", "game.yaml")); err != nil || string(b) != game {
				t.Fatal(err, string(b))
			}
			if held {
				const deferFlag = "--defer-disc-review"
				projected := inspect(flag, deferFlag)
				missing := projected["Unresolved"]
				if missing.Deferred || missing.Preview == nil || !missing.Preview.Deferred || missing.Preview.Status != "projected" ||
					len(missing.Preview.Discs) != 1 || len(missing.Preview.Releases) != 0 || projected["Orbit"].Preview.Deferred {
					t.Fatal(missing, missing.Preview, projected["Orbit"].Preview)
				}
				if out := run("inspect", "--preview-v2", flag, deferFlag); strings.Count(out, "Deferred disc review") != 1 {
					t.Fatal(out)
				}
				var deferred catalogfold.MigrationReport
				if out := run("migrate", flag, deferFlag, "--json"); json.Unmarshal([]byte(out), &deferred) != nil ||
					!strings.Contains(out, `"deferred_disc_reviews"`) || len(deferred.Deferred) != 1 || deferred.Deferred[0] != "Unresolved" ||
					deferred.Revision == "" || len(deferred.Holds) > 0 || len(deferred.Assembled) != 1 {
					t.Fatal(out)
				}
				if out := run("migrate", flag, deferFlag, "--apply", "--revision", deferred.Revision); !strings.Contains(out, `Deferred disc review for "Unresolved"`) || !strings.Contains(out, "Published.") {
					t.Fatal(out)
				}
				var native []inspectedCard
				if out := run("inspect", "--json"); json.Unmarshal([]byte(out), &native) != nil || len(native) != 2 || native[0].Deferred ||
					native[1].Folder != "Unresolved" || !native[1].Deferred || native[1].Version != 2 || native[1].Releases != 0 ||
					native[1].Discs != 1 || len(native[1].Holds) != 2 || !strings.Contains(strings.Join(native[1].Holds, "\n"), "default_release:") {
					t.Fatal(out)
				}
				if out := run("inspect"); strings.Count(out, "Deferred disc review") != 1 {
					t.Fatal(out)
				}
				return
			}
			if code, out := commandOutput(t, "catalog", "migrate", "--data-root", root, "--platform", "Console", "--apply", "--revision", plan.Revision); code != 2 {
				t.Fatal("confirmed assembled plan without the flag", code, out)
			}
			if out := run("migrate", flag, "--apply", "--revision", plan.Revision); !strings.Contains(out, `Assembled disc set "Orbit" / "Orbit (USA)"`) || !strings.Contains(out, "Published.") {
				t.Fatal(out)
			}
			if row := inspect(flag)["Orbit"]; row.Version != 2 || row.DiscSets != 1 || row.Fingerprints != 2 || row.Preview == nil || row.Preview.Status != "native" || len(row.Preview.Suggestions) > 0 {
				t.Fatal(row)
			}
			var noop catalogfold.MigrationReport
			if out := run("migrate", flag, "--json"); json.Unmarshal([]byte(out), &noop) != nil || !noop.Noop || len(noop.Assembled) > 0 {
				t.Fatal(out)
			}
			documents := func() [2]string {
				t.Helper()
				var docs [2]string
				for i, filename := range []string{"game.yaml", "fingerprints.yaml"} {
					data, err := os.ReadFile(filepath.Join(platform, "Orbit", filename))
					if err != nil {
						t.Fatal(err)
					}
					docs[i] = string(data)
				}
				return docs
			}
			native := documents()
			history := func(dst any, args ...string) {
				t.Helper()
				argv := append([]string{"catalog", "history"}, args...)
				code, out := commandOutput(t, append(argv, "--json", "--data-root", root)...)
				if code != 0 || json.Unmarshal([]byte(out), dst) != nil {
					t.Fatal(args, code, out)
				}
			}
			var records []catalogfold.HistoryEntry
			history(&records)
			if len(records) != 1 {
				t.Fatal(records)
			}
			id := records[0].ID
			for _, action := range []string{"undo", "redo"} {
				var plan catalogfold.HistoryEntry
				history(&plan, action, id)
				if !plan.Eligible || plan.Revision == "" {
					t.Fatal(action, plan)
				}
				var result catalogfold.ReverseResult
				history(&result, action, id, "--apply", "--revision", plan.Revision)
				if !result.Published || result.Reverses != id {
					t.Fatal(action, result)
				}
				id = result.ID
				want := native
				if action == "undo" {
					want = [2]string{game, fp}
				}
				if documents() != want {
					t.Fatalf("%s changed document bytes", action)
				}
			}
		})
	}
}
