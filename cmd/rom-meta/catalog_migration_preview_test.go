package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectPreviewV2(t *testing.T) {
	root := t.TempDir()
	write := func(rel, data string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	const original = "title: Orbit\ndefault_release: Plus\nreleases: {regular: {authority: {source: no-intro, entry_id: '001'}}, Plus: {authority: {source: no-intro, entry_id: '001'}}}\n"
	write("platforms/Console/_Game/game.yaml", original)
	write("platforms/Console/Series/game.yaml", "title: Series\ndefault_release: 'Game (Disc 1)'\nreleases: {'Game (Disc 1)': {}, 'Game (Disc 2)': {}}\n")
	write("platforms/Console/Sat/game.yaml", "title: Sat\ndefault_release: Sat\nreleases: {Sat: {}, d1: {}, d2: {}}\ndisc_sets: {Sat: {discs: [{number: 1, preferred: d1}, {number: 2, preferred: d2}]}}\n")
	write("review.yaml", "platform: Console\neditions: [{from: _Game, game: _Game, edition: expanded, releases: [Plus]}]\n")
	write("profile.yaml", `schema_version: 1
target: es-de
titles: {mode: regional, labels: keep, variants: auto}
media_overrides:
  - {game: platforms/Console/_Game, release: Plus, role: cover, path: media/regular/front.png}
`)
	args := []string{"catalog", "inspect", "--platform", "Console", "--data-root", root, "--review", filepath.Join(root, "review.yaml"), "--profile", filepath.Join(root, "profile.yaml")}
	if code, _ := commandOutput(t, args...); code == 0 {
		t.Fatal("accepted review without preview")
	}
	args = append(args, "--preview-v2")
	code, out := commandOutput(t, append(args, "--json")...)
	var rows []inspectedCard
	if code != 0 || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 3 {
		t.Fatal(code, out)
	}
	m := map[string]*migrationPreview{}
	for _, row := range rows {
		m[row.Folder] = row.Preview
	}
	p := m["_Game"]
	if p == nil || len(p.RepeatedIDs) != 2 || p.Status != "projected" || p.Edition != "expanded" || len(p.Pins) != 1 || p.Pins[0].Edition != "expanded" || p.Pins[0].Path != "media/regular/front.png" {
		t.Fatal(out)
	}
	if m["Sat"].RenamedSets["Sat"] != "Sat (set 2)" || m["Series"].Status != "held" || len(m["Series"].Suggestions) != 1 || m["Series"].Suggestions[0].Status != "candidate" {
		t.Fatal(out)
	}
	if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, "expanded") || !strings.Contains(out, "candidate") {
		t.Fatal(code, out)
	}
	for _, bad := range []string{"platform: Other\neditions: []", "editions: [{from: _Game, game: Sat, edition: plus}]", "editions: [{from: absent, game: absent, edition: plus}]", "variants: [{game: _Game, kind: hack}]"} {
		write("review.yaml", bad)
		if code, out := commandOutput(t, args...); code == 0 {
			t.Fatal(out)
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "platforms/Console/_Game/game.yaml")); err != nil || string(b) != original {
		t.Fatal(err, string(b))
	}
	if files, err := os.ReadDir(filepath.Join(root, "platforms/Console")); err != nil || len(files) != 3 {
		t.Fatal(err, files)
	}
}
