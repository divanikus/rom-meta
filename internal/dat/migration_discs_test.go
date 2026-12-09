package dat

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func assemblyPair(t *testing.T, first, second string, change func(string, string) (string, string)) *cm.Card {
	t.Helper()
	g := "title: Story\ndefault_release: " + first + "\nreleases:\n"
	f := "items:\n"
	for i, name := range []string{first, second} {
		g += fmt.Sprintf("  %q: {title: Story, regions: [USA], languages: [en], authority: {source: redump, entry_name: %q, version: '1.0'}, note: custom}\n", name, name)
		for _, n := range []int{i + 1, 3} {
			f += fmt.Sprintf("  - release: %q\n    file: {name: track%d-%d.bin, sha1: '%s'}\n", name, i, n, strings.Repeat(fmt.Sprint(n), 40))
		}
	}
	if change != nil {
		g, f = change(g, f)
	}
	c, err := cm.Decode("Story", []byte(g), []byte(f))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMigrationDiscSequences(t *testing.T) {
	for _, tc := range []struct {
		a, b  string
		start int
	}{
		{"Disc 0", "Disc 1", 0}, {"Disc I", "Disc II", 1}, {"Disc A", "Disc B", 1}, {"CD 01 of 02", "CD 02 of 02", 1}, {"Disk 1", "Disk 2", 1},
	} {
		t.Run(tc.a, func(t *testing.T) {
			a, b := "Story (USA) ("+tc.a+")", "Story (USA) ("+tc.b+")"
			c := assemblyPair(t, a, b, nil)
			before := InferV2DiscKeys(c)
			next, decisions, err := AssembleMigrationDiscs(c)
			if err != nil {
				t.Fatal(err)
			}
			if len(decisions) != 1 || decisions[0].Status != "assembled" || before.Candidates != 1 || !reflect.DeepEqual(before, InferV2DiscKeys(c)) {
				t.Fatal(decisions)
			}
			v, err := cm.PreviewV2(next, nil)
			if err != nil {
				t.Fatal(err)
			}
			ed, key, ok := v.Default()
			if !ok || ed != "base" || key != "Story (USA)" {
				t.Fatal(ed, key)
			}
			r := v.Game.Editions[ed].Releases[key]
			ds := r.DiscSet
			if ds == nil || ds.Boot != nil || len(ds.Discs) != 2 || ds.Discs[0].Number != tc.start || ds.Discs[1].Disc != b || ds.Discs[0].Label != strings.Fields(tc.a)[1] || len(v.Fingerprints.Items) != 4 || v.Fingerprints.Items[0].Disc != a || v.Game.Discs[b].Extra["note"].Value != "custom" || v2Field(ds.Extra, "inference", "rule") != migrationDiscRule || len(v2Field(ds.Extra, "inference", "declaration_sha256")) != 64 {
				t.Fatal(ds)
			}
			again, x, err := AssembleMigrationDiscs(next)
			if err != nil || len(x) != 0 || again != next {
				t.Fatal(x, err)
			}
		})
	}
}

func TestMigrationDiscEvidenceRefusals(t *testing.T) {
	const a, b = "Story (USA) (Disc 1)", "Story (USA) (Disc 2)"
	sum := strings.Repeat("2", 40)
	for _, tc := range []struct {
		name, old, new string
		fp             bool
	}{
		{"gap", "Disc 2", "Disc 3", false},
		{"mixed marker", "Disc 2", "Disk 2", false},
		{"different authorities", "source: redump", "source: custom", false},
		{"missing authority name", "entry_name: \"Story (USA) (Disc 1)\"", "entry_name: Story", false},
		{"no region", "regions: [USA]", "regions: []", false},
		{"malformed regions", "regions: [USA]", "regions: [{name: USA}]", false},
		{"revision", "version: '1.0'", "version: '2.0'", false},
		{"different language", "languages: [en]", "languages: [fr]", false},
		{"beta", "title: Story,", "status: beta, title: Story,", false},
		{"tag", "title: Story,", "tags: [demo], title: Story,", false},
		{"wrong title", "title: Story,", "title: Other,", false},
		{"filename only", ", sha1: '" + sum + "'", "", true},
		{"shared tracks only", sum, strings.Repeat("3", 40), true},
		{"different algorithms", "sha1: '" + sum + "'", "sha256: '" + strings.Repeat("1", 64) + "'", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := assemblyPair(t, a, b, func(g, f string) (string, string) {
				input := &g
				if tc.fp {
					input = &f
				}
				if !strings.Contains(*input, tc.old) {
					t.Fatal("broken fixture")
				}
				n := 1
				if tc.name == "gap" || tc.name == "mixed marker" {
					n = -1
					f = strings.ReplaceAll(f, tc.old, tc.new)
				}
				*input = strings.Replace(*input, tc.old, tc.new, n)
				return g, f
			})
			n, ds, err := AssembleMigrationDiscs(c)
			if err == nil || n != c || len(ds) == 0 || ds[0].Status == "assembled" {
				t.Fatal(ds, err)
			}
		})
	}
}

func TestMigrationDiscCardEvidence(t *testing.T) {
	const a, b = "Story (USA) (Disc 1)", "Story (USA) (Disc 2)"
	for label, extra := range map[string]string{
		"different pressing length": `  Side (Disc 1): {}
  Side (Disc 2): {}
  Side (Disc 3): {}
disc_sets:
  Side:
    discs:
      - {number: 1, preferred: "Side (Disc 1)"}
      - {number: 2, preferred: "Side (Disc 2)"}
      - {number: 3, preferred: "Side (Disc 3)"}
`,
		"development build":       "",
		"only one complete group": "  Other (Disc 2): {}\n",
	} {
		t.Run(label, func(t *testing.T) {
			c := assemblyPair(t, a, b, func(g, f string) (string, string) {
				if extra == "" {
					g = strings.ReplaceAll(g, "(USA)", "(USA) (Beta)")
					f = strings.ReplaceAll(f, "(USA)", "(USA) (Beta)")
				}
				return g + extra, f
			})
			if n, _, err := AssembleMigrationDiscs(c); err == nil || n != c {
				t.Fatal("partially accepted", n, err)
			}
		})
	}
}
