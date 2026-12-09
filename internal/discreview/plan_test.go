package discreview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func putCard(t *testing.T, root, platform, folder, game, fp string) string {
	t.Helper()
	dir := filepath.Join(root, "platforms", platform, folder)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for f, s := range map[string]string{"game.yaml": game, "fingerprints.yaml": fp} {
		if s != "" {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

func TestPlanDeterministicAndReadOnly(t *testing.T) {
	root := t.TempDir()
	dir := putCard(t, root, "A", "Orbit", evidenceGame, evidenceFP)
	putCard(t, root, "B", "Orbit", evidenceGame, evidenceFP)
	putCard(t, root, "A", "Extra", "schema_version: 2\ntitle: Extra\neditions: {}\ndiscs: {other: {hold: owner}}\n", "")
	var last string
	for _, order := range [][]string{{"B", "A"}, {"A", "B"}} {
		got, err := Plan(root, order, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Cards) != 2 || got.Fragments != 4 || got.Defaults != 2 || got.Counts["review"] != 2 {
			t.Fatalf("%+v", got)
		}
		row := got.Cards[0]
		if row.Platform != "A" || len(row.Source) != 64 || len(row.Groups) != 1 || len(row.Remaining) != 0 || len(row.Related) != 1 || row.Related[0].Kind != "same_folder" || row.Draft != nil {
			t.Fatalf("%+v", row)
		}
		requireEvidence(t, row.Findings, "info", "risky_default", "source_reference", "variant_base")
		raw, err := json.Marshal(got)
		if err != nil || last != "" && string(raw) != last {
			t.Fatal("unstable report", err)
		}
		last = string(raw)
	}
	if names, err := os.ReadDir(dir); err != nil || len(names) != 2 {
		t.Fatal(names, err)
	}
	for f, s := range map[string]string{"game.yaml": evidenceGame, "fingerprints.yaml": evidenceFP} {
		if raw, err := os.ReadFile(filepath.Join(dir, f)); err != nil || string(raw) != s {
			t.Fatal("document changed", f, err)
		}
	}
	got, err := Plan(root, []string{"A"}, "", nil)
	if err != nil || got.Counts["candidate"] != 1 || got.Cards[0].Edition != "base" || got.Cards[0].LogicalDefault != "Orbit" {
		t.Fatal(got, err)
	}
	putCard(t, root, "A", "Orbit", strings.Replace(evidenceGame, "entry ", "obsolete ", 1), evidenceFP)
	got, err = Plan(root, []string{"A"}, "", nil)
	if err != nil || got.Counts["blocked"] != 1 {
		t.Fatal(got, err)
	}
	requireEvidence(t, got.Cards[0].Findings, "hold", "stale_review")
}

func TestPlanScopeAndOtherPositions(t *testing.T) {
	root := t.TempDir()
	putCard(t, root, "Old", "Story", "title: Story\nreleases: {entry: {}}\n", "")
	for _, names := range [][]string{nil, {"Old"}, {"Old", "Old"}, {".."}, {"X/Y"}} {
		if _, err := Plan(root, names, "", nil); err == nil {
			t.Fatal(names)
		}
	}
	a := &Proposal{Platform: "One", Folder: "First", Fragments: []Member{DescribeKey("Story (EU) (Disc 1)")}}
	b := &Proposal{Platform: "One", Folder: "Movie", Fragments: []Member{DescribeKey("Story (EU) (Disc 3)")}}
	c := &Proposal{Platform: "Two", Folder: "First", Fragments: []Member{DescribeKey("Story (EU) (Disc 2)")}}
	d := &Proposal{Platform: "Three", Folder: "First", Fragments: []Member{DescribeKey("Story (USA) (Disc 2)")}}
	relate([]*Proposal{a, b, c, d})
	if len(a.Related) != 3 || a.Related[0].Kind != "possible_companion" || a.Related[1].Kind != "same_folder" || a.Related[2].Kind != "check_other_positions" || len(b.Related) != 1 || len(c.Groups) != 0 {
		t.Fatal(a.Related, b.Related, c.Groups)
	}
}

func TestCompanionBoundaries(t *testing.T) {
	if complementary(DescribeKey("Story (EU) (Disc 1) (Rev 1)"), DescribeKey("Story (EU) (Disc 2)")) ||
		complementary(DescribeKey("Story (EU) (Disc 1)"), DescribeKey("Story (EU) (Disc 3)")) {
		t.Fatal("mismatched issue")
	}
}

func TestPartialAndUnresolved(t *testing.T) {
	a := Proposal{Groups: []Group{{}}, Remaining: []string{"extra"}}
	if a.classify() != "partial" {
		t.Fatal(a)
	}
	a.Groups = nil
	if a.classify() != "unresolved" {
		t.Fatal(a)
	}
	a.Findings = []Finding{{Severity: "hold", Code: "missing_payload"}}
	if a.classify() != "blocked" {
		t.Fatal(a)
	}
}

func TestProjectionConflictsAndExplicitDefault(t *testing.T) {
	for _, tc := range []struct{ name, extra, want string }{
		{"name taken", "  base: {releases: {Orbit: {}}}", "blocked"},
		{"split edition", "  a: {releases: {one: {}}}\n  b: {releases: {two: {}}}", "blocked"},
		{"separate release", "  base: {releases: {other: {}}}", "candidate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			game := strings.Replace(evidenceGame, "editions: {}", "editions:\n"+tc.extra, 1)
			putCard(t, root, "Console", "Orbit", game, evidenceFP)
			got, err := Plan(root, []string{"Console"}, "", nil)
			if err != nil || len(got.Cards) != 1 {
				t.Fatal(got, err)
			}
			r := got.Cards[0]
			if r.Status != tc.want {
				t.Fatal(r)
			}
			if tc.want == "blocked" {
				requireEvidence(t, r.Findings, "hold", "projection_conflict")
			} else if r.LogicalDefault != "Orbit" || r.Default != "Orbit (Disc 1) (Install)" {
				t.Fatal(r)
			}
		})
	}
}

func TestProjectionPreservesExistingSingleton(t *testing.T) {
	root := t.TempDir()
	game := strings.Replace(evidenceGame, "editions: {}", "editions: {base: {releases: {other: {}}}}", 1)
	game = strings.Replace(game, "    - 'default_release: \"Orbit (Disc 1) (Install)\" has no playable release'\n  default_release: Orbit (Disc 1) (Install)\n", "", 1)
	putCard(t, root, "Console", "Orbit", game, evidenceFP)
	got, err := Plan(root, []string{"Console"}, "", nil)
	if err != nil || got.Counts["candidate"] != 1 || got.Cards[0].LogicalDefault != "other" {
		t.Fatal(got, err)
	}
}
