package dat

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func loadDiscDecisions(t *testing.T, rows string, cards ...*cm.Card) (*MigrationReview, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "review.yaml")
	if err := os.WriteFile(path, []byte("platform: Console\ndisc_sets:\n"+rows), 0600); err != nil {
		t.Fatal(err)
	}
	return LoadMigrationReview(path, "Console", cards)
}

func TestMigrationReviewOptional(t *testing.T) {
	c := assemblyPair(t, "Story (Disc 1)", "Story (Disc 2)", nil)
	row := fmt.Sprintf(`  - game: Story
    source_sha256: %s
    confirmed: true
    sets:
      - name: Story
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (Disc 1)}
          - {number: 2, disc: Story (Disc 2), optional: true}
`, reviewSource(c))
	for _, value := range []string{"'true'", "yes", "null", "1", "[]"} {
		if _, err := loadDiscDecisions(t, strings.Replace(row, "optional: true", "optional: "+value, 1), c); err == nil {
			t.Fatal(value)
		}
	}
	resolve := func(text string) (*cm.Card, []DiscSetDecision, error) {
		t.Helper()
		review, err := loadDiscDecisions(t, text, c)
		if err != nil {
			t.Fatal(err)
		}
		return review.ResolveDiscs(c, true)
	}
	for _, bad := range []string{
		strings.Replace(row, "number: 1", "number: 1, optional: true", 1),
		strings.Replace(row, "expected_discs: 2", "expected_discs: 2\n        boot: 2", 1),
	} {
		if _, _, err := resolve(bad); err == nil {
			t.Fatal(bad)
		}
	}
	next, decisions, err := resolve(row)
	if err != nil || len(decisions) != 1 || len(decisions[0].Members) != 2 || decisions[0].Members[0].Optional || !decisions[0].Members[1].Optional {
		t.Fatal(decisions, err)
	}
	native, err := cm.PreviewV2(next, nil)
	if err != nil {
		t.Fatal(err)
	}
	digest := func(c *cm.Card) string {
		return v2Field(c.Game.Editions["base"].Releases["Story"].DiscSet.Extra, "inference", "declaration_sha256")
	}
	replay, again, err := ReplayReviewedDiscs(c, native)
	if err != nil || !reflect.DeepEqual(decisions, again) || digest(native) == "" || digest(replay) != digest(native) {
		t.Fatal(again, err)
	}
	required, _, err := resolve(strings.Replace(row, ", optional: true", "", 1))
	if err != nil || digest(required) == digest(native) {
		t.Fatal("optional flag absent from digest", err)
	}
	explicit, _, err := resolve(strings.Replace(row, "optional: true", "optional: false", 1))
	if err != nil || digest(required) != digest(explicit) {
		t.Fatal("changed required slot digest", err)
	}
}

func TestMigrationReviewAddon(t *testing.T) {
	const one, two = "Story (Disc 1)", "Story (Disc 2)"
	c := assemblyPair(t, one, two, nil)
	parent, err := cm.Decode("Orbit", []byte("title: Orbit\nreleases: {Orbit: {}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	row := fmt.Sprintf(`  - game: Story
    source_sha256: %s
    confirmed: true
    addon_for: {card: Orbit, releases: [Story (Disc 2), Story (Disc 1)]}
`, reviewSource(c))
	for _, bad := range []string{
		strings.Replace(row, "Orbit", "orbit", 1),
		strings.Replace(row, "Orbit", "Story", 1),
		strings.Replace(row, "Orbit", "Missing", 1),
		strings.Replace(row, "Orbit", "Orbit, unknown: value", 1),
		strings.Replace(row, "[Story (Disc 2), Story (Disc 1)]", "[]", 1),
		strings.Replace(row, reviewSource(c), strings.Repeat("0", 64), 1),
		row + "    standalone: [Story (Disc 1)]\n",
	} {
		if _, err := loadDiscDecisions(t, bad, c, parent); err == nil {
			t.Fatal(bad)
		}
	}
	parent.Game.AddonFor = &cm.AddonFor{Card: "Other"}
	if _, err := loadDiscDecisions(t, row, c, parent); err == nil {
		t.Fatal("accepted add-on chain")
	}
	parent.Game.AddonFor = nil
	extra, err := cm.Decode("Orbit", []byte("title: Orbit\nreleases: {Orbit (Disc 1): {}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	second := fmt.Sprintf("  - {game: Orbit, source_sha256: %s, confirmed: true, addon_for: {card: Story, releases: [Orbit (Disc 1)]}}\n", reviewSource(extra))
	if _, err := loadDiscDecisions(t, row+second, c, extra); err == nil {
		t.Fatal("accepted reviewed cycle")
	}
	for _, bad := range []string{
		strings.Replace(row, "true", "false", 1),
		strings.Replace(row, "Story (Disc 2), ", "", 1),
		strings.Replace(row, "Story (Disc 2)", "Story (Disc 1)", 1),
	} {
		review, err := loadDiscDecisions(t, bad, c, parent)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := review.ResolveDiscs(c, true); err == nil {
			t.Fatal(bad)
		}
	}
	review, err := loadDiscDecisions(t, row, c, parent)
	if err != nil {
		t.Fatal(err)
	}
	next, ds, err := review.ResolveDiscs(c, true)
	if err != nil || len(ds) != 2 || ds[0].Status != "addon" || ds[0].Name != one || ds[1].Name != two || ds[1].AddonFor != "Orbit" {
		t.Fatal(ds, err)
	}
	native, err := cm.PreviewV2(next, []cm.EditionPlacement{{From: c.Folder, Game: c.Folder, Edition: "second", Releases: []string{two}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, again, err := ReplayReviewedDiscs(c, native); err != nil || !reflect.DeepEqual(ds, again) {
		t.Fatal(again, err)
	}
	for _, target := range []*cm.AddonFor{nil, {Card: "Another"}} {
		native.Game.AddonFor = target
		if _, _, err := ReplayReviewedDiscs(c, native); err == nil {
			t.Fatal("accepted changed target", target)
		}
	}
	native.Game.AddonFor = &cm.AddonFor{Card: "Orbit"}
	delete(native.Game.Editions["second"].Releases[two].Extra, "addon_review")
	if _, _, err := ReplayReviewedDiscs(c, native); err == nil {
		t.Fatal("accepted missing marker")
	}
}

func TestMigrationAddonEvidence(t *testing.T) {
	const key = "Story (Disc 1)"
	marked, err := cm.Decode("Story", []byte("title: Story\nreleases: {Story (Disc 1): {addon_review: {rule: "+addonRule+"}}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveDiscReview(marked, discReview{Standalone: []string{key}}); err == nil {
		t.Fatal("reinterpreted add-on marker as standalone")
	}
	for _, entry := range []string{"tags: [Disc 1 of 2]", "standalone_review: custom", "addon_review: custom", "authority: {entry_name: Story (Disc 2)}"} {
		c, err := cm.Decode("Story", []byte("title: Story\nreleases: {Story (Disc 1): {"+entry+"}}\n"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := resolveAddon(c, reviewAddon{Card: "Orbit", Releases: []string{"Story (Disc 1)"}}); err == nil {
			t.Fatal(entry)
		}
	}
}

func TestMigrationReviewDATRefresh(t *testing.T) {
	rows := addonRows()
	keys := []string{rows[0].Name, rows[1].Name, rows[2].Name}
	for _, addon := range []bool{false, true} {
		input := rows
		review := discReview{AddonFor: &reviewAddon{Card: "Orbit", Releases: keys}}
		if !addon {
			input = []datGame{refreshGame("Voices (Japan) (Disc 1)", "1", "a"), refreshGame("Voices (Japan) (Disc 2)", "2", "b")}
			review = discReview{Sets: []reviewSet{{Name: "Voices (Japan)", Expected: 2, Discs: []reviewSlot{{Number: 1, Disc: input[0].Name}, {Number: 2, Disc: input[1].Name, Optional: true}}}}}
		}
		g := "title: Voices\ndefault_release: " + input[0].Name + "\nreleases:\n"
		fp := "items:\n"
		for _, row := range input {
			g += fmt.Sprintf("  %[1]q: {title: Voices, regions: [Japan], authority: {source: redump, entry_name: %[1]q, entry_id: %[2]q}}\n", row.Name, row.ID)
			fp += fmt.Sprintf("  - {release: %q, file: {name: %q, size: 4096, sha1: %q}}\n", row.Name, row.ROMs[0].Name, row.ROMs[0].SHA1)
		}
		old, err := cm.Decode("Voices", []byte(g), []byte(fp))
		if err != nil {
			t.Fatal(err)
		}
		resolved, _, err := resolveDiscReview(old, review)
		if err != nil {
			t.Fatal(err)
		}
		native, err := cm.PreviewV2(resolved, nil)
		if err != nil {
			t.Fatal(err)
		}
		input[0].ID = "44"
		incoming, _, err := buildV2(Plan{Authority: "redump", PlatformName: "Sony - PlayStation", InputPath: "snapshot.dat"}, bundleV2Games(input), ImportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		cards, moves := refreshed(t, []*cm.Card{native}, incoming)
		if len(cards) != 1 || len(moves) != 0 {
			t.Fatal(cards, moves)
		}
		got := cards[0]
		if _, _, err := ReplayReviewedDiscs(old, got); err != nil {
			t.Fatal(err)
		}
		rel := got.Game.Editions["base"].Releases
		if addon {
			if got.Game.AddonFor.Card != "Orbit" || len(rel) != 3 || rel[keys[0]].Authority["entry_id"].Value != "44" {
				t.Fatal(got.Game)
			}
		} else if !rel["Voices (Japan)"].DiscSet.Discs[1].Optional || got.Game.Discs[input[0].Name].Authority["entry_id"].Value != "44" {
			t.Fatal(got.Game)
		}
	}
}
