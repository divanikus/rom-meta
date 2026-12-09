package dat

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

const mainGame = `title: Story
default_release: Story (USA)
releases:
  Story (USA):
    authority: {source: redump, entry_name: Story (USA), serial: S-12}
    regions: [USA]
    reserved_by_owner: {key: 42}
  Story (USA) (Bonus Disc):
    authority: {source: redump, entry_name: Story (USA) (Bonus Disc), serial: S-32}
    regions: [USA]
  Story (Europe): {}
variants:
  translated:
    kind: translation
    based_on: Story (USA)
sources:
  sample:
    matches:
      - {release: Story (USA), title: localized}
`
const mainFP = `items:
  - {release: Story (USA), file: {name: story.bin}}
  - {release: Story (USA) (Bonus Disc), file: {name: bonus.bin}}
  - {release: Story (Europe), file: {name: eu.bin}}
`
const mainRow = `  - game: Story
    source_sha256: %s
    confirmed: true
    sets:
      - name: Story (USA) (set 2)
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (USA), main: true}
          - {number: 2, disc: Story (USA) (Bonus Disc), optional: true}
`

func mainFixture(t *testing.T, game, fp string) (*cm.Card, string) {
	t.Helper()
	c, err := cm.Decode("Story", []byte(game), []byte(fp))
	if err != nil {
		t.Fatal(err)
	}
	return c, fmt.Sprintf(mainRow, reviewSource(c))
}

func TestMigrationReviewMain(t *testing.T) {
	const key = "Story (USA)"
	const name = "Story (USA) (set 2)"
	c, row := mainFixture(t, mainGame, mainFP)
	draft, err := MigrationReviewTemplate("Console", []*cm.Card{c}, true)
	if err != nil || strings.Contains(string(draft), "main: true") {
		t.Fatal(err, string(draft))
	}
	if _, _, err := AssembleMigrationDiscs(c); err == nil {
		t.Fatal("automatic main promotion")
	}
	review, err := loadDiscDecisions(t, row, c)
	if err != nil {
		t.Fatal(err)
	}
	next, ds, err := review.ResolveDiscs(c, true)
	if err != nil || len(ds) != 1 || ds[0].Reason != reviewedMainRule || !ds[0].Members[0].Main || ds[0].Members[1].Main || !ds[0].Members[1].Optional {
		t.Fatal(err, ds)
	}
	if c.Game.Discs[key] != nil || c.Fingerprints.Items[0].Release != key || c.Game.Variants["translated"].BasedOn.Release != key || c.Game.Sources["sample"].Matches[0].Targets[0].Release != key {
		t.Fatal("modified original card")
	}
	split := cm.EditionPlacement{Game: "Story", From: "Story", Edition: "europe", Title: "Europe", Releases: []string{"Story (Europe)"}}
	whole := cm.EditionPlacement{Game: "Story", From: "Story", Edition: "retail", Title: "International"}
	for _, placements := range [][]cm.EditionPlacement{nil, {split}, {whole}, {split, whole}} {
		native, err := cm.PreviewV2(next, placements)
		if err != nil {
			t.Fatal(err)
		}
		ed, def, ok := native.Default()
		if !ok || def != name || native.Game.Discs[key].Extra["reserved_by_owner"].Kind == 0 || native.Fingerprints.Items[0].Disc != key || native.Game.Variants["translated"].BasedOn.Disc != key || native.Game.Sources["sample"].Matches[0].Targets[0].Disc != key {
			t.Fatal(def, native)
		}
		set := native.Game.Editions[ed].Releases[name].DiscSet
		if set.Boot != nil || set.Discs[0].Role != "game" || set.Discs[1].Role != "bonus" || !set.Discs[1].Optional || set.Discs[0].Label != "" || set.Discs[1].Label != "" {
			t.Fatal(set)
		}
		if _, replayed, err := ReplayReviewedDiscs(c, native); err != nil || !reflect.DeepEqual(replayed, ds) {
			t.Fatal(err, replayed)
		}
	}
	for _, tamper := range []func(*cm.Card){
		func(n *cm.Card) { n.Fingerprints.Items[0].Disc = key + " (Bonus Disc)" },
		func(n *cm.Card) { n.Game.Variants["translated"].BasedOn.Disc = key + " (Bonus Disc)" },
		func(n *cm.Card) { n.Game.Sources["sample"].Matches[0].Targets[0].Disc = key + " (Bonus Disc)" },
		func(n *cm.Card) { delete(n.Game.Discs[key].Extra, "reserved_by_owner") },
		func(n *cm.Card) { n.Game.Editions["base"].DefaultRelease = "Story (Europe)" },
		func(n *cm.Card) { n.Game.Editions["base"].Releases[name].DiscSet.Discs[1].Optional = false },
		func(n *cm.Card) { n.Game.Editions["base"].Releases[name].DiscSet.Discs[1].Role = "play" },
		func(n *cm.Card) { delete(n.Game.Editions["base"].Releases[name].DiscSet.Extra, "inference") },
		func(n *cm.Card) {
			ds := n.Game.Editions["base"].Releases[name].DiscSet
			inference := ds.Extra["inference"]
			for i := 0; i < len(inference.Content); i += 2 {
				if inference.Content[i].Value == "declaration_sha256" {
					inference.Content[i+1].Value = "changed"
				}
			}
		},
		func(n *cm.Card) {
			d := &n.Game.Editions["base"].Releases[name].DiscSet.Discs[0]
			d.Extra = cm.Extras{"disc": n.Game.Discs[key].Extra["reserved_by_owner"]}
		},
	} {
		n, err := cm.PreviewV2(next, nil)
		if err != nil {
			t.Fatal(err)
		}
		tamper(n)
		if _, _, err := ReplayReviewedDiscs(c, n); err == nil {
			t.Fatal("accepted altered main projection")
		}
	}
}

func TestMigrationReviewMainScope(t *testing.T) {
	c, row := mainFixture(t, mainGame, mainFP)
	for _, value := range []string{"'true'", "yes", "null", "1", "[]"} {
		if _, err := loadDiscDecisions(t, strings.Replace(row, "main: true", "main: "+value, 1), c); err == nil {
			t.Fatal(value)
		}
	}
	reject := func(c *cm.Card, row string) {
		t.Helper()
		review, err := loadDiscDecisions(t, row, c)
		if err != nil {
			t.Fatal(err)
		}
		if next, _, err := review.ResolveDiscs(c, true); err == nil || next != c {
			t.Fatal(row, err)
		}
	}
	for _, pair := range [][2]string{
		{"confirmed: true", "confirmed: false"}, {"main: true", "main: false"}, {"main: true", "main: true, optional: true"},
		{"number: 1", "number: 0"}, {"optional: true", "optional: false"}, {"optional: true", "optional: true, main: true"},
		{"main: true", "main: true, alternatives: [Story (Europe)]"}, {"disc: Story (USA),", "disc: Story (Europe),"},
		{"Story (USA) (set 2)", "Story (USA)"}, {"optional: true", "optional: true, alternatives: [Story (Europe)]"},
	} {
		reject(c, strings.Replace(row, pair[0], pair[1], 1))
	}
	for _, change := range [][2]string{
		{"(Bonus Disc)", "(Disc 2)"}, {"(Bonus Disc)", "(Disc 3) (Bonus Disc)"}, {"(Bonus Disc)", "(Rev 2) (Bonus Disc)"},
		{"Story (USA)", "Story (USA) (Demo)"}, {"Story (USA)", "Story (USA) (Track 1)"},
		{"source: redump", "source: no-intro"}, {"entry_name: Story (USA),", "entry_name: Story (Asia),"},
	} {
		sub := func(s string) string { return strings.ReplaceAll(s, change[0], change[1]) }
		card, review := mainFixture(t, sub(mainGame), sub(mainFP))
		reject(card, sub(review))
	}
}
