package dat

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func deferredNativeInput(t *testing.T, raw *cm.Card) *cm.Card {
	t.Helper()
	v, err := raw.WithDeferredDiscs()
	if err != nil {
		t.Fatal(err)
	}
	c, err := cm.PreviewV2(v, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNativeReviewedSharedSingleDisc(t *testing.T) {
	raw := assemblyPair(t, "Story (Disc 1)", "Story (Disc 2)", nil)
	c := deferredNativeInput(t, raw)
	form := fmt.Sprintf(`platform: Console
disc_sets:
  - game: Story
    source_sha256: %s
    confirmed: true
    default_release: Original
    sets:
      - name: Original
        expected_discs: 1
        discs: [{number: 1, disc: Story (Disc 1)}]
      - name: Boxed
        expected_discs: 2
        discs: [{number: 1, disc: Story (Disc 1)}, {number: 2, disc: Story (Disc 2)}]
`, reviewSource(c))
	out, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(form))
	if err != nil {
		t.Fatal(err)
	}
	ed := out[0].Game.Editions["base"]
	if ed.DefaultRelease != "Original" || len(ed.Releases["Original"].DiscSet.Discs) != 1 || len(ed.Releases["Boxed"].DiscSet.Discs) != 2 || len(out[0].Fingerprints.Items) != len(c.Fingerprints.Items) {
		t.Fatal(ed)
	}
}

func TestNativeReviewedAddonAndStrictBindings(t *testing.T) {
	c := deferredNativeInput(t, assemblyPair(t, "Story (Disc 1)", "Story (Disc 2)", nil))
	parent, err := cm.Decode("Orbit", []byte("schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {Orbit: {}}}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	row := fmt.Sprintf(`  - game: Story
    source_sha256: %s
    confirmed: true
    addon_for: {card: Orbit, releases: [Story (Disc 1), Story (Disc 2)]}
`, reviewSource(c))
	header := fmt.Sprintf("platform: Console\naddon_sources: {Orbit: %s}\ndisc_sets:\n", reviewSource(parent))
	form := header + row
	cards := []*cm.Card{c, parent}
	for _, bad := range []string{header + row + row, "platform: Console\ndisc_sets:\n" + row, strings.Replace(form, "Orbit: ", "Unused: 1, Orbit: ", 1), strings.Replace(form, reviewSource(parent), "wrong", 1), strings.Replace(form, reviewSource(c), "wrong", 1), strings.Replace(form, "true", "false", 1), strings.Replace(form, "true", "yes", 1), strings.Replace(form, "addon_for", "unrecognized", 1), strings.Replace(form, "Console", "Other", 1), strings.Replace(form, ", Story (Disc 2)", "", 1), form + "---\n{}\n"} {
		if _, _, err := ProjectReviewedDiscs("Console", cards, []byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	out, ops, err := ProjectReviewedDiscs("Console", cards, []byte(form))
	if err != nil || len(out) != 1 || len(ops) != 2 || ops[0].Status != "addon" || out[0].Game.AddonFor.Card != "Orbit" || out[0].Game.SchemaVersion != 3 || out[0].HasDeferredDiscs() || !c.HasDeferredDiscs() {
		t.Fatal(out, ops, err)
	}
	for _, f := range out[0].Fingerprints.Items {
		if f.Disc != "" || f.Edition != "base" || f.Release == "" {
			t.Fatal(f)
		}
	}
}

func TestNativeReviewedMainAndAlternatives(t *testing.T) {
	raw, _ := mainFixture(t, mainGame, mainFP)
	main := deferredNativeInput(t, raw)
	press := deferredNativeInput(t, pressingFixture(t, nil))
	form := "platform: Console\ndisc_sets:\n" + fmt.Sprintf(mainRow, reviewSource(main)) + fmt.Sprintf(`  - game: Orbit
    source_sha256: %s
    confirmed: true
    add_alternatives:
      - {set: %q, number: 1, disc: %q}
`, reviewSource(press), pressingSet, pressingAlt)
	cards := []*cm.Card{main, press}
	for _, bad := range []string{strings.Replace(form, "number: 1, disc: \"Orbit", "number: 2, disc: \"Orbit", 1), strings.Replace(form, "optional: true", "optional: false", 1), strings.Replace(form, "expected_discs: 2", "expected_discs: 2\n        boot: 1", 1)} {
		if bad == form {
			t.Fatal("invalid fixture")
		}
		if _, _, err := ProjectReviewedDiscs("Console", cards, []byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	out, ops, err := ProjectReviewedDiscs("Console", cards, []byte(form))
	if err != nil || len(out) != 2 || len(ops) != 2 || out[0].Folder != "Orbit" || ops[1].Status != "extended" {
		t.Fatal(out, ops, err)
	}
	set := out[0].Game.Editions["base"].Releases[pressingSet].DiscSet
	if set.Boot == nil || *set.Boot != 2 || !slices.Equal(set.Discs[0].Alternatives, []string{pressingAlt}) {
		t.Fatal(set)
	}
	game := out[1].Game
	if game.Editions["base"].DefaultRelease != "Story (USA) (set 2)" || game.Variants["translated"].BasedOn.Disc != "Story (USA)" || game.Discs["Story (USA)"].Extra["reserved_by_owner"].Kind == 0 || game.Sources["sample"].Matches[0].Targets[0].Disc != "Story (USA)" {
		t.Fatal(game)
	}
}

func TestNativeReviewedPreservesIncomingReference(t *testing.T) {
	source := deferredNativeInput(t, assemblyPair(t, "Story (Disc 1)", "Story (Disc 2)", nil))
	g, fp := source.OriginalDocuments()
	g = []byte(strings.Replace(string(g), "\ndiscs:\n", "\ndiscs:\n    Preview: {title: Demo}\n", 1))
	c, err := cm.Decode("Story", g, fp)
	if err != nil {
		t.Fatal(err)
	}
	other, err := cm.Decode("Magazine", []byte(`schema_version: 2
title: Magazine
editions:
  base:
    releases:
      Issue:
        disc_set:
          discs:
            - {number: 1, disc: Issue}
            - {number: 2, card: Story, disc: Preview}
discs:
  Issue: {}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	form := fmt.Sprintf(`platform: Console
disc_sets:
  - game: Story
    source_sha256: %s
    confirmed: true
    sets:
      - name: Complete
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (Disc 1)}
          - {number: 2, disc: Story (Disc 2)}
`, reviewSource(c))
	cards := []*cm.Card{c, other}
	if err := cm.Validate(cards); err != nil {
		t.Fatal(err)
	}
	changed, _, err := ProjectReviewedDiscs("Console", cards, []byte(form))
	if err != nil || len(changed) != 1 || changed[0].Game.Discs["Preview"] == nil {
		t.Fatal(changed, err)
	}
	if err := cm.Validate([]*cm.Card{changed[0], other}); err != nil {
		t.Fatal(err)
	}
}
