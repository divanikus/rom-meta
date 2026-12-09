package dat

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

const pressingSet = "Orbit (Japan)"
const pressingMain = "Orbit (Japan) (Disc 1) (2M, 3M)"
const pressingAlt = "Orbit (Japan) (Disc 1) (4M)"
const pressingTwo = "Orbit (Japan) (Disc 2)"

func pressingFixture(t *testing.T, edit func(string, string) (string, string), extra ...string) *cm.Card {
	t.Helper()
	g := "title: Orbit\ndefault_release: " + pressingMain + "\nreleases:\n"
	f := "items:\n"
	for i, key := range append([]string{pressingMain, pressingTwo, pressingAlt}, extra...) {
		g += fmt.Sprintf("  %[1]q: {title: Orbit, regions: [Japan], authority: {source: redump, entry_name: %[1]q, serial: XYZ, version: '1.001'}}\n", key)
		f += fmt.Sprintf("  - {release: %q, file: {name: track.bin, sha1: '%040x'}}\n", key, i+1)
	}
	g += fmt.Sprintf("disc_sets:\n  %q:\n    boot: 2\n    inference: {rule: prior}\n    discs:\n      - {number: 1, preferred: %q}\n      - {number: 2, preferred: %q}\n", pressingSet, pressingMain, pressingTwo)
	if edit != nil {
		g, f = edit(g, f)
	}
	c, err := cm.Decode("Orbit", []byte(g), []byte(f))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func pressingRow(t *testing.T, c *cm.Card, platform string) discReview {
	t.Helper()
	data, err := MigrationReviewTemplate(platform, []*cm.Card{c}, true)
	var input migrationInput
	if err != nil || cm.DecodeReview(data, &input) != nil || len(input.DiscSets) != 1 {
		t.Fatal(err, string(data))
	}
	return input.DiscSets[0]
}

func TestMigrationAlternativeSiblingAndReplay(t *testing.T) {
	const altB = "Orbit (Japan) (Disc 1) (5M)"
	const edition = "Orbit (Japan) (Collectors Edition)"
	c := pressingFixture(t, nil, altB, "Orbit (Japan) (Disc 1) (Collectors Edition)", "Orbit (Japan) (Disc 2) (Collectors Edition)")
	row := pressingRow(t, c, testSubtitleSat)
	want := []reviewAlternative{{pressingSet, 1, pressingAlt}, {pressingSet, 1, altB}}
	if bool(row.Confirmed) || !slices.Equal(row.AddAlternatives, want) || len(row.Sets) != 1 || row.Sets[0].Name != edition {
		t.Fatal(row)
	}
	if _, _, err := resolveDiscReview(c, discReview{AddAlternatives: want}); err == nil {
		t.Fatal("unaccounted sibling")
	}
	resolved, ds, err := resolveDiscReview(c, row)
	if err != nil || len(ds) != 2 || ds[0].Status != "extended" || len(ds[0].Members) != 1 || ds[1].Status != "assembled" {
		t.Fatal(ds, err)
	}
	native, err := cm.PreviewV2(resolved, []cm.EditionPlacement{{Game: "Orbit", From: "Orbit", Edition: "boxed"}})
	if err != nil {
		t.Fatal(err)
	}
	set := native.Game.Editions["boxed"].Releases[pressingSet].DiscSet
	if set.Discs[0].Disc != pressingMain || !slices.Equal(set.Discs[0].Alternatives, []string{pressingAlt, altB}) || *set.Boot != 2 || v2Field(set.Extra, "inference", "rule") != "prior" || v2Field(set.Extra, "reviewed_alternatives", "rule") != pressingRule {
		t.Fatal(set)
	}
	if _, decisions, err := ReplayReviewedDiscs(c, native); err != nil || len(decisions) != 2 {
		t.Fatal(err, decisions)
	}
	delete(set.Extra, "reviewed_alternatives")
	if _, _, err := ReplayReviewedDiscs(c, native); err == nil {
		t.Fatal("replayed without review marker")
	}
	if !c.LegacyDiscFragment(pressingAlt) || len(c.Game.Editions["base"].Releases[pressingSet].DiscSet.Discs[0].Alternatives) > 0 {
		t.Fatal("changed v1 projection")
	}
	row.Sets[0].Discs[0].Alternatives = []string{pressingAlt}
	if _, _, err := resolveDiscReview(c, row); err == nil {
		t.Fatal("reused addition in sibling set")
	}
}

func TestMigrationAlternativeFallback(t *testing.T) {
	c := pressingFixture(t, nil)
	if len(pressingRow(t, c, testSubtitleSat).AddAlternatives) != 1 || len(pressingRow(t, c, "Console").AddAlternatives) != 0 {
		t.Fatal("unexpected platform coverage")
	}
	for _, pair := range [][2]string{
		{"serial: XYZ", "serial: ABC"}, {"serial: XYZ", "serial: ''"}, {"version: '1.001'", "version: '1.002'"}, {"version: '1.001'", "version: ''"},
		{"regions: [Japan]", "regions: [USA]"}, {"source: redump", "source: other"}, {"title: Orbit,", "title: Other,"},
		{"name: track.bin", "name: only.cue"}, {fmt.Sprintf("%040x", 1), fmt.Sprintf("%040x", 3)},
		{"inference: {rule: prior}", "reviewed_alternatives: custom"},
		{"preferred: \"" + pressingMain + "\"", "preferred: \"" + pressingMain + "\", hold: owner"},
		{"entry_name: \"" + pressingMain + "\"", "entry_name: tampered"},
	} {
		c := pressingFixture(t, func(g, f string) (string, string) {
			return strings.Replace(g, pair[0], pair[1], 1), strings.Replace(f, pair[0], pair[1], 1)
		})
		r := pressingRow(t, c, testSubtitleSat)
		if len(r.AddAlternatives) != 0 || len(r.Sets) == 0 {
			t.Fatal(pair, r)
		}
		if _, _, err := resolveDiscReview(c, discReview{AddAlternatives: []reviewAlternative{{pressingSet, 1, pressingAlt}}}); err == nil {
			t.Fatal(pair)
		}
	}
	for _, change := range []func(string, string) (string, string){
		func(g, f string) (string, string) { return strings.ReplaceAll(g, "version: '1.001'", "version: ''"), f },
		func(g, f string) (string, string) {
			return strings.ReplaceAll(g, " (4M)", " (Rev A) (4M)"), strings.ReplaceAll(f, " (4M)", " (Rev A) (4M)")
		},
		func(g, f string) (string, string) {
			return strings.ReplaceAll(g, " (4M)", " (Disc 2) (4M)"), strings.ReplaceAll(f, " (4M)", " (Disc 2) (4M)")
		},
		func(g, f string) (string, string) {
			return g + strings.Replace(strings.Split(g, "disc_sets:\n")[1], "\""+pressingSet+"\":", "Other:", 1), f
		},
	} {
		if row := pressingRow(t, pressingFixture(t, change), testSubtitleSat); len(row.AddAlternatives) > 0 {
			t.Fatal(row)
		}
	}
	for _, bad := range []reviewAlternative{{pressingSet, 2, pressingAlt}, {"another", 1, pressingAlt}, {pressingSet, 1, pressingMain}} {
		if _, _, err := resolveDiscReview(c, discReview{AddAlternatives: []reviewAlternative{bad}}); err == nil {
			t.Fatal(bad)
		}
	}
}
