package dat

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

const companionOne = "Story (Japan) (Disc 1)"
const companionTwo = "Story (Japan) (Disc 2) (Photo Album)"

func companionFixture(t *testing.T, first, second string, edit func(string, string) (string, string)) *cm.Card {
	t.Helper()
	return subtitleFixture(t, first, second, "PCPX 96012", "PAPX 90909, PCPX 96013", func(g, f string) (string, string) {
		g = strings.ReplaceAll(g, "regions: [USA]", "regions: [Japan]")
		if edit != nil {
			return edit(g, f)
		}
		return g, f
	})
}

func TestMigrationCompanionDraft(t *testing.T) {
	for _, caption := range []string{"Photo Album", "Premium CD-ROM", "Tokusei Premium Disc", "Taisen Sen'you Disc", "Memory Bank Disc", "CM Collection III", "Official Catalog CD-ROM", "What's Next 1999 Aug", "Example Trial Version"} {
		const suffix = " (Shokai Genteiban)"
		a, b := companionOne+suffix, "Story (Japan) (Disc 2) ("+caption+")"+suffix
		c := companionFixture(t, a, b, nil)
		got := subtitleDraftForTest(t, testSubtitlePS, c)
		if len(got) != 1 || got[0].Name != "Story (Japan)"+suffix || got[0].Expected != 2 || got[0].Boot != nil || !reflect.DeepEqual(got[0].Discs, []reviewSlot{{Number: 1, Disc: a}, {Number: 2, Disc: b}}) {
			t.Fatal(caption, got)
		}
		if _, _, err := AssembleMigrationDiscs(c); err == nil {
			t.Fatal("automatically assembled", caption)
		}
	}
}

func TestMigrationCompanionReviewPrompt(t *testing.T) {
	c := companionFixture(t, companionOne, companionTwo, nil)
	data, err := MigrationReviewTemplate(testSubtitlePS, []*cm.Card{c}, true)
	if err != nil {
		t.Fatal(err)
	}
	var input migrationInput
	if err := cm.DecodeReview(data, &input); err != nil || len(input.DiscSets) != 1 {
		t.Fatal(string(data), err)
	}
	row := input.DiscSets[0]
	if bool(row.Confirmed) || row.AddonFor != nil || !strings.Contains(row.Reason, "required by default") || !strings.Contains(row.Reason, "Mark a slot optional") || strings.Contains(string(data), "optional:") {
		t.Fatal(string(data))
	}
}

func TestMigrationCompanionConflict(t *testing.T) {
	check := func(c *cm.Card) {
		t.Helper()
		fallback := subtitleDraftForTest(t, "Console", c)
		if got := subtitleDraftForTest(t, testSubtitlePS, c); len(fallback) < 2 || !reflect.DeepEqual(got, fallback) {
			t.Fatal(got, fallback)
		}
	}
	for _, p := range [][2]string{
		{companionOne, "Story (Japan) (Disc 2) (Unrecognized Title)"},
		{companionOne, companionTwo + " (Deluxe Pack)"},
		{companionOne + " (Rev 1)", companionTwo + " (Rev 2)"},
		{companionOne, "Story (Japan) (Disc 2) (Ja)"},
		{companionOne, "Story (Japan) (Disc 3) (Photo Album)"},
		{companionOne, companionTwo + " (Disc 3)"},
	} {
		check(companionFixture(t, p[0], p[1], nil))
	}
	for _, change := range [][2]string{
		{"PCPX 96013", "PCPX 96016"}, {"PCPX 96013", "SLPM 96013"}, {"PCPX 96012", ""},
		{"regions: [Japan]", "regions: [USA]"}, {"languages: [en]", "languages: [ja]"},
		{"source: redump", "source: other"}, {"note: custom", "tags: [revision]"},
		{"track1-2.bin", "track1-2.cue"}, {"entry_name: \"Story (Japan) (Disc 1)\"", "entry_name: wrong"},
	} {
		c := companionFixture(t, companionOne, companionTwo, func(g, f string) (string, string) {
			if !strings.Contains(g+f, change[0]) {
				t.Fatal(change)
			}
			return strings.Replace(g, change[0], change[1], 1), strings.Replace(f, change[0], change[1], 1)
		})
		check(c)
	}
	if s := subtitleDraftForTest(t, testSubtitleSat, companionFixture(t, companionOne, companionTwo, nil)); len(s) != 2 {
		t.Fatal(s)
	}
}

func TestMigrationCompanionOccupiedRelease(t *testing.T) {
	for _, tc := range []struct {
		serial, other string
		ok            bool
	}{
		{"SLPS 00011", "", true}, {"PCPX-96012", "", false}, {"SLPS 00011, PCPX 96013", "", false}, {"unknown", "", false},
		{"SLPS 00011", "  Story (Japan) (set 2): {}\n", false},
	} {
		c := companionFixture(t, companionOne, companionTwo, func(g, f string) (string, string) {
			g = strings.Replace(g, "default_release: "+companionOne, "default_release: Story (Japan)", 1)
			return g + fmt.Sprintf("  Story (Japan): {title: Story, authority: {source: redump, entry_name: Story (Japan), serial: %q}}\n", tc.serial) + tc.other, f
		})
		sets := subtitleDraftForTest(t, testSubtitlePS, c)
		if !tc.ok {
			if len(sets) != 2 {
				t.Fatal(tc, sets)
			}
			continue
		}
		if len(sets) != 1 || sets[0].Name != "Story (Japan) (set 2)" {
			t.Fatal(sets)
		}
		v, _, err := resolveReviewed(c, sets)
		if err != nil {
			t.Fatal(err)
		}
		if _, key, ok := v.Default(); !ok || key != "Story (Japan)" {
			t.Fatal(key)
		}
	}
}

func TestMigrationSubtitleExplicitRevision(t *testing.T) {
	for _, tc := range []struct {
		version, annotation string
		tags                int
		ok                  bool
	}{
		{"Rev 1", " (Rev 1)", 2, true}, {"Rev 2", " (Rev 1)", 2, false}, {"Rev 1", "", 2, false}, {"Rev 1", " (Rev 1)", 1, false}, {"", " (Rev 1)", 2, false},
	} {
		c := subtitleFixture(t, subtitleOne+tc.annotation, subtitleTwo+tc.annotation, "SLPS 01234", "SLPS 01235", func(g, f string) (string, string) {
			g = strings.ReplaceAll(g, "version: '1.0'", "version: '"+tc.version+"'")
			return strings.Replace(g, "note: custom", "tags: [revision]", tc.tags), f
		})
		sets := subtitleDraftForTest(t, testSubtitlePS, c)
		if (len(sets) == 1) != tc.ok || tc.ok && sets[0].Name != "Story (USA) (Rev 1)" {
			t.Fatal(tc, sets)
		}
	}
}
