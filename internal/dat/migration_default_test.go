package dat

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

const defaultStory = `title: Story
default_release: Story (Disc 1)
releases:
  Story (Disc 1): {}
  Story (Disc 2): {}
  Story (Disc 2) (Rev 1): {}
disc_sets:
  Original:
    discs:
      - {number: 1, preferred: Story (Disc 1)}
      - {number: 2, preferred: Story (Disc 2)}
`

const existingRevised = `  Revised:
    discs:
      - {number: 1, preferred: Story (Disc 1)}
      - {number: 2, preferred: Story (Disc 2) (Rev 1)}
`

const reviewRevised = `    sets:
      - name: Revised
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (Disc 1)}
          - {number: 2, disc: Story (Disc 2) (Rev 1)}
`

func defaultStoryCard(t *testing.T, data string) (*cm.Card, string) {
	t.Helper()
	c, err := cm.Decode("Story", []byte(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, fmt.Sprintf("  - game: Story\n    source_sha256: %s\n    confirmed: true\n", reviewSource(c))
}

func TestMigrationReviewDefault(t *testing.T) {
	owners := []string{"Original", "Revised"}
	for _, existing := range []bool{false, true} {
		src, sets, count := defaultStory, reviewRevised, 2
		if existing {
			src, sets, count = src+existingRevised, "", 1
		}
		c, header := defaultStoryCard(t, src)
		resolve := func(choice string) (*cm.Card, []DiscSetDecision, error) {
			t.Helper()
			row := header + sets
			if choice != "" {
				row += fmt.Sprintf("    default_release: %q\n", choice)
			}
			r, err := loadDiscDecisions(t, row, c)
			if err != nil {
				t.Fatal(err)
			}
			return r.ResolveDiscs(c, true)
		}
		for _, bad := range []string{"", "revised", "Story (Disc 1)", "Revised "} {
			next, ds, err := resolve(bad)
			if err == nil || next != c || len(ds) == 0 {
				t.Fatal(bad, ds, err)
			}
			d := ds[len(ds)-1]
			if d.Status != "ambiguous_default" || d.Name != "" || d.Card != "Story" || d.DefaultDisc != "Story (Disc 1)" || !slices.Equal(d.DefaultOwners, owners) {
				t.Fatal(bad, ds, err)
			}
		}
		for _, choice := range owners {
			next, ds, err := resolve(choice)
			if err != nil || len(ds) != count {
				t.Fatal(ds, err)
			}
			d := ds[count-1]
			if d.Name != choice || d.Status != "default" || d.Card != "Story" || d.DefaultDisc != "Story (Disc 1)" || !slices.Equal(d.DefaultOwners, owners) {
				t.Fatal(d)
			}
			if _, ok := c.Game.Extra["default_review"]; ok || next.Game.Extra["default_release"].Value != d.DefaultDisc {
				t.Fatal("mutated source or replaced physical default")
			}
			native, err := cm.PreviewV2(next, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, key, ok := native.Default(); !ok || key != choice {
				t.Fatal(key)
			}
			replay, again, err := ReplayReviewedDiscs(c, native)
			if err != nil || !reflect.DeepEqual(ds, again) {
				t.Fatal(again, err)
			}
			if _, key, ok := replay.Default(); !ok || key != choice {
				t.Fatal(key)
			}
			marker := native.Game.Extra["default_review"]
			for _, field := range []string{"rule", "release", "disc", "declaration_sha256", "other", ""} {
				var data map[string]string
				if err := marker.Decode(&data); err != nil {
					t.Fatal(err)
				}
				var n yaml.Node
				data[field] = "changed"
				if err := n.Encode(data); err != nil {
					t.Fatal(err)
				}
				native.Game.Extra["default_review"] = n
				if field == "" {
					delete(native.Game.Extra, "default_review")
				}
				if _, _, err := ReplayReviewedDiscs(c, native); err == nil {
					t.Fatal("accepted changed marker", field)
				}
			}
			native.Game.Extra["default_review"] = marker
			native.Game.Editions["base"].DefaultRelease = owners[1-slices.Index(owners, choice)]
			if _, _, err := ReplayReviewedDiscs(c, native); err == nil {
				t.Fatal("accepted changed native default")
			}
		}
	}
}

func TestMigrationReviewDefaultScope(t *testing.T) {
	c, header := defaultStoryCard(t, defaultStory)
	for _, value := range []string{"null", "1", "false", "''", "[]", "{}"} {
		if _, err := loadDiscDecisions(t, header+reviewRevised+"    default_release: "+value+"\n", c); err == nil {
			t.Fatal(value)
		}
	}
	const selected = "    default_release: Revised\n"
	for _, row := range []string{
		header + selected,
		header + selected + "    standalone: [Story (Disc 2) (Rev 1)]\n",
		header + selected + "    addon_for: {card: Story, releases: []}\n",
		strings.Replace(header, reviewSource(c), "stale", 1) + selected + reviewRevised,
	} {
		if _, err := loadDiscDecisions(t, row, c); err == nil {
			t.Fatal(row)
		}
	}
	pending, err := loadDiscDecisions(t, strings.Replace(header, "confirmed: true", "confirmed: false", 1)+selected+reviewRevised, c)
	if err != nil {
		t.Fatal(err)
	}
	if next, _, err := pending.ResolveDiscs(c, true); err == nil || next != c {
		t.Fatal("unconfirmed choice applied")
	}
	for _, src := range []string{
		defaultStory + "default_review: user-data\n",
		strings.Replace(defaultStory, "default_release: Story (Disc 1)", "default_release: Story (Disc 2) (Rev 1)", 1),
	} {
		card, h := defaultStoryCard(t, src)
		r, err := loadDiscDecisions(t, h+selected+reviewRevised, card)
		if err != nil {
			t.Fatal(err)
		}
		if next, _, err := r.ResolveDiscs(card, true); err == nil || next != card {
			t.Fatal("overrode an extension or unique default")
		}
	}
}

func TestMigrationReviewDefaultDraft(t *testing.T) {
	partial, _ := defaultStoryCard(t, defaultStory)
	draft, err := MigrationReviewTemplate("Console", []*cm.Card{partial}, true)
	if err != nil || !strings.Contains(string(draft), "set default_release") || strings.Contains(string(draft), "default_release:") {
		t.Fatal(string(draft), err)
	}
	c, _ := defaultStoryCard(t, defaultStory+existingRevised)
	for _, assemble := range []bool{false, true} {
		draft, err := MigrationReviewTemplate("Console", []*cm.Card{c}, assemble)
		if err != nil {
			t.Fatal(err)
		}
		var input migrationInput
		if err := cm.DecodeReview(draft, &input); err != nil || len(input.DiscSets) != 1 {
			t.Fatal(string(draft), err)
		}
		row := input.DiscSets[0]
		if bool(row.Confirmed) || row.DefaultRelease != "" || row.Source != reviewSource(c) || !strings.Contains(row.Reason, "Original") || !strings.Contains(row.Reason, "Revised") {
			t.Fatal(string(draft))
		}
		r, err := loadDiscDecisions(t, strings.SplitN(string(draft), "disc_sets:\n", 2)[1], c)
		if err != nil {
			t.Fatal(err)
		}
		for _, review := range []*MigrationReview{r, {}} {
			next, ds, err := review.ResolveDiscs(c, assemble)
			if err == nil || next != c || len(ds) != 1 || ds[0].Status != "ambiguous_default" {
				t.Fatal("expected candidates without selection", ds, err)
			}
		}
	}
}
