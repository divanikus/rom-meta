package dat

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

const (
	testSubtitlePS  = "Sony - PlayStation"
	testSubtitleSat = "Sega - Saturn"
	subtitleOne     = "Story (USA) (Disc 1) (East)"
	subtitleTwo     = "Story (USA) (Disc 2) (West)"
)

func subtitleFixture(t *testing.T, first, second, serial1, serial2 string, change func(string, string) (string, string)) *cm.Card {
	t.Helper()
	return assemblyPair(t, first, second, func(g, f string) (string, string) {
		for key, serial := range map[string]string{first: serial1, second: serial2} {
			marker := fmt.Sprintf("entry_name: %q", key)
			g = strings.Replace(g, marker, fmt.Sprintf("%s, serial: %q", marker, serial), 1)
		}
		if change != nil {
			return change(g, f)
		}
		return g, f
	})
}

func subtitleDraftForTest(t *testing.T, platform string, c *cm.Card) []reviewSet {
	t.Helper()
	data, err := MigrationReviewTemplate(platform, []*cm.Card{c}, true)
	if err != nil {
		t.Fatal(err)
	}
	var input migrationInput
	if err := cm.DecodeReview(data, &input); err != nil {
		t.Fatal(err, string(data))
	}
	if len(input.DiscSets) != 1 || input.DiscSets[0].Confirmed || input.DiscSets[0].Source != reviewSource(c) {
		t.Fatal(string(data))
	}
	return input.DiscSets[0].Sets
}

func TestMigrationSubtitleDraft(t *testing.T) {
	const edition = " (Premium Package)"
	a, b := subtitleOne+edition, subtitleTwo+edition
	for _, tc := range []struct{ name, platform, first, second string }{
		{"sequential", testSubtitlePS, "SLPS 01234, SLPM 71111", "SLPM 72222, SLPS 01235"},
		{"ten thousand", testSubtitlePS, "SLES-00530", "SLES-10530"},
		{"same Saturn serial", testSubtitleSat, "T-1234H-09", "T-1234H-09"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := subtitleFixture(t, a, b, tc.first, tc.second, func(g, f string) (string, string) {
				// An ordinary complete group must survive beside the two fragments.
				return g + "  Story (Europe) (Disc 1): {}\n  Story (Europe) (Disc 2): {}\n", f
			})
			groups := subtitleDraftForTest(t, tc.platform, c)
			if len(groups) != 2 {
				t.Fatal(groups)
			}
			want := map[string][]string{
				"Story (USA)" + edition: {a, b},
				"Story (Europe)":        {"Story (Europe) (Disc 1)", "Story (Europe) (Disc 2)"},
			}
			for _, g := range groups {
				keys, ok := want[g.Name]
				if !ok || g.Expected != 2 || len(g.Discs) != 2 || g.Boot != nil {
					t.Fatal(g)
				}
				for j, d := range g.Discs {
					if d.Disc != keys[j] || d.Number != j+1 || len(d.Alternatives) > 0 {
						t.Fatal(d)
					}
				}
				delete(want, g.Name)
			}
			x, err := MigrationReviewTemplate(tc.platform, []*cm.Card{c}, false)
			y, againErr := MigrationReviewTemplate(tc.platform, []*cm.Card{c}, false)
			if err != nil || againErr != nil || !bytes.Equal(x, y) {
				t.Fatal("unstable draft", err, againErr)
			}
			if n, _, err := AssembleMigrationDiscs(c); err == nil || n != c {
				t.Fatal("draft changed automatic assembly")
			}
		})
	}
}

func TestMigrationSubtitleRefusals(t *testing.T) {
	// An unsupported platform supplies the ordinary, ungrouped template.
	check := func(t *testing.T, platform string, c *cm.Card) {
		t.Helper()
		fallback := subtitleDraftForTest(t, "Console", c)
		if actual := subtitleDraftForTest(t, platform, c); len(fallback) < 2 || !reflect.DeepEqual(actual, fallback) {
			t.Fatalf("got %+v, want %+v", actual, fallback)
		}
	}
	for _, tc := range []struct{ name, first, second string }{
		{"missing slot", subtitleOne, "Story (USA) (Disc 3) (West)"},
		{"different region in key", subtitleOne, "Story (Europe) (Disc 2) (West)"},
		{"pressings", "Story (USA) (Disc 1) (1M)", "Story (USA) (Disc 2) (2M)"},
		{"asymmetric bonus", "Story (USA) (Disc 1)", "Story (USA) (Disc 2) (Premium CD-ROM)"},
		{"edition names", "Story (USA) (Disc 1) (Limited Edition)", "Story (USA) (Disc 2) (Deluxe Edition)"},
		{"beta without tags", subtitleOne + " (Beta)", subtitleTwo + " (Beta)"},
		{"different revision labels", subtitleOne + " (Rev 1)", subtitleTwo + " (Rev 2)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, testSubtitlePS, subtitleFixture(t, tc.first, tc.second, "SLPS 01234", "SLPS 01235", nil))
		})
	}
	for _, tc := range []struct{ name, platform, first, second string }{
		{"serial prefix", testSubtitlePS, "SLPS 01234", "SLPM 01235"},
		{"serial gap", testSubtitlePS, "SLPS 01234", "SLPS 01236"},
		{"serial too long", testSubtitlePS, "SLPS 012340", "SLPS 012350"},
		{"reversed serials", testSubtitlePS, "SLPS 01235", "SLPS 01234"},
		{"Saturn mismatch", testSubtitleSat, "T-1234G", "T-1235G"},
		{"Saturn absent", testSubtitleSat, "", ""},
		{"other platform", "Sony - PlayStation 2", "SLPS 01234", "SLPS 01235"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, tc.platform, subtitleFixture(t, subtitleOne, subtitleTwo, tc.first, tc.second, nil))
		})
	}
	for _, tc := range []struct{ name, old, new string }{
		{"regions", "regions: [USA]", "regions: [Japan]"},
		{"languages", "languages: [en]", "languages: [fr]"},
		{"version", "version: '1.0'", "version: '2.0'"},
		{"revision", "note: custom", "revision: Rev A"},
		{"tag", "note: custom", "tags: [demo]"},
		{"authority", "source: redump", "source: custom"},
		{"cue only", "track1-2.bin", "track1-2.CUE"},
		{"shared audio only", strings.Repeat("2", 40), strings.Repeat("3", 40)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := subtitleFixture(t, subtitleOne, subtitleTwo, "SLPS 01234", "SLPS 01235", func(g, f string) (string, string) {
				if !strings.Contains(g+f, tc.old) {
					t.Fatal("fixture field missing")
				}
				return strings.Replace(g, tc.old, tc.new, 1), strings.Replace(f, tc.old, tc.new, 1)
			})
			check(t, testSubtitlePS, c)
		})
	}
	t.Run("longer sibling", func(t *testing.T) {
		c := subtitleFixture(t, subtitleOne, subtitleTwo, "SLPS 01234", "SLPS 01235", func(g, f string) (string, string) {
			return g + "  Side (Disc 1): {}\n  Side (Disc 2): {}\n  Side (Disc 3): {}\n", f
		})
		check(t, testSubtitlePS, c)
	})
	t.Run("hash reused on another release", func(t *testing.T) {
		c := subtitleFixture(t, subtitleOne, subtitleTwo, "SLPS 01234", "SLPS 01235", func(g, f string) (string, string) {
			return g + "  Other: {}\n", f + "  - {release: Other, file: {name: other.bin, sha1: '" + strings.Repeat("2", 40) + "'}}\n"
		})
		check(t, testSubtitlePS, c)
	})
}

// East and West repeat across editions but only at one position each.
// Premium Package repeats across positions and must stay in the set key.
func TestMigrationSubtitleParallelEditions(t *testing.T) {
	c := subtitleFixture(t, subtitleOne, subtitleTwo, "SLPS 01234", "SLPS 01235", func(g, f string) (string, string) {
		for i, key := range []string{subtitleOne, subtitleTwo} {
			name := key + " (Premium Package)"
			g += fmt.Sprintf("  %q: {title: Story, regions: [USA], languages: [en], authority: {source: redump, entry_name: %q, serial: SLPS 0234%d}}\n", name, name, i)
			f += fmt.Sprintf("  - {release: %q, file: {name: bonus%d.bin, sha1: '%040x'}}\n", name, i, i+4)
		}
		return g, f
	})
	sets := subtitleDraftForTest(t, testSubtitlePS, c)
	if len(sets) != 2 {
		t.Fatal(sets)
	}
	for _, s := range sets {
		suffix := strings.TrimPrefix(s.Name, "Story (USA)")
		if (suffix != "" && suffix != " (Premium Package)") || len(s.Discs) != 2 || s.Discs[0].Disc != subtitleOne+suffix || s.Discs[1].Disc != subtitleTwo+suffix {
			t.Fatal(s)
		}
	}
}

func TestMigrationSubtitleSerialChain(t *testing.T) {
	for _, tc := range []struct {
		list []string
		want bool
	}{
		{[]string{"SLPS 01001, SLPM 00800", "SLPS 01002, SLPM 00750", "SLPM 00751"}, false},
		{[]string{"SLES-00530", "SLES-10530", "SLES-10531"}, false},
		{[]string{"SLES-00530#GER", "SLES-10530#GER", "SLES-20530#GER"}, true},
	} {
		if consecutiveSerials(tc.list) != tc.want {
			t.Errorf("serials %q: expected %v", tc.list, tc.want)
		}
	}
}
