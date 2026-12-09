package dat

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

func TestMigrationReviewStrictDraft(t *testing.T) {
	a, b := "Story (Disc 1)", "Story (Disc 2)"
	c := assemblyPair(t, a, b, nil)
	cards := []*cm.Card{c}
	data, err := MigrationReviewTemplate("Console", cards, false)
	if err != nil {
		t.Fatal(err)
	}
	auto, err := MigrationReviewTemplate("Console", cards, true)
	if err != nil || bytes.Contains(auto, []byte("confirmed")) {
		t.Fatal(string(auto), err)
	}
	path := filepath.Join(t.TempDir(), "review.yaml")
	load := func(text string, cards []*cm.Card) (*MigrationReview, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return LoadMigrationReview(path, "Console", cards)
	}
	pending, err := load(string(data), cards)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := pending.ResolveDiscs(c, true); err == nil {
		t.Fatal("pending row fell back to automatic assembly")
	}
	if _, err := loadV2Review(path, "Console"); err == nil {
		t.Fatal("DAT accepted migration-only decisions")
	}
	for _, pair := range [][2]string{{"Console", "Other"}, {"platform: Console", ""}, {"game: Story", "game: Missing"}, {"confirmed: false", "confirmed: yes"}, {"confirmed: false", "confirmed: 'true'"}, {"confirmed: false", "confirmed: true\n      extra: true"}, {"number: 1", "slot: 1"}, {"number: 1", "number: '1'"}, {"disc: Story (Disc 2)", "disc: Story (Disc 2)\n              card: Other"}} {
		text := strings.Replace(string(data), pair[0], pair[1], 1)
		if text == string(data) {
			t.Fatal(pair, string(data))
		}
		if _, err := load(text, cards); err == nil {
			t.Fatal(text)
		}
	}
	changed := assemblyPair(t, a, b, func(g, f string) (string, string) { return g, f + "\n" })
	if _, err := load(string(data), []*cm.Card{changed}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatal(err)
	}
	var input migrationInput
	if err := yaml.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	input.DiscSets = append(input.DiscSets, input.DiscSets[0])
	dup, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := load(string(dup), cards); err == nil {
		t.Fatal("duplicate review accepted")
	}
}

func TestMigrationReviewedPressings(t *testing.T) {
	c, err := cm.Decode("Story", []byte(`title: Story
default_release: Story (Disc 1) (1M)
releases:
  Story (Disc 1) (1M): {}
  Story (Disc 1) (2M): {}
  Story (Disc 2): {}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	boot := 2
	row := reviewSet{Name: "Story", Expected: 2, Boot: &boot, Discs: []reviewSlot{
		{Number: 1, Disc: "Story (Disc 1) (1M)", Alternatives: []string{"Story (Disc 1) (2M)"}},
		{Number: 2, Disc: "Story (Disc 2)"},
	}}
	resolved, decisions, err := resolveReviewed(c, []reviewSet{row})
	if err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 1 || decisions[0].Reason != reviewedDiscRule || *decisions[0].Boot != 2 || len(decisions[0].Members[0].Alternatives) != 1 {
		t.Fatal(decisions)
	}
	native, err := cm.PreviewV2(resolved, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReplayReviewedDiscs(c, native); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []reviewSlot{
		{Number: 1, Disc: "Story (Disc 1) (1M)"},
		{Number: 1, Disc: "Story (Disc 1) (1M)", Alternatives: []string{"Story (Disc 2)"}},
		{Number: 1, Disc: "Missing"},
		{Number: 0, Disc: "Story (Disc 1) (1M)", Alternatives: []string{"Story (Disc 1) (2M)"}},
	} {
		row.Discs[0] = bad
		if _, _, err := resolveReviewed(c, []reviewSet{row}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestMigrationReviewSharedDiscDraft(t *testing.T) {
	c, err := cm.Decode("Story", []byte(`title: Story
default_release: Story (Disc 1) (B)
releases:
  Story (Disc 1) (A): {}
  Story (Disc 1) (B): {}
  Story (Disc 2): {}
disc_sets:
  Original:
    discs:
      - {number: 1, preferred: Story (Disc 1) (A)}
      - {number: 2, preferred: Story (Disc 2)}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := MigrationReviewTemplate("Console", []*cm.Card{c}, true)
	if err != nil {
		t.Fatal(err)
	}
	var input migrationInput
	if err := cm.DecodeReview(draft, &input); err != nil {
		t.Fatal(err)
	}
	r := input.DiscSets[0]
	if !strings.Contains(r.Reason, "Story (Disc 2)") || bool(r.Confirmed) || len(r.Sets[0].Discs) != 1 {
		t.Fatal(string(draft))
	}
	if _, _, err := resolveReviewed(c, r.Sets); err == nil {
		t.Fatal("short set accepted")
	}
	r.Sets[0].Discs = append(r.Sets[0].Discs, reviewSlot{Number: 2, Disc: "Story (Disc 2)"})
	if _, _, err := resolveReviewed(c, r.Sets); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Story (Disc 1 of 3)", "Story (Disc II)", "Story (Disc B)", "Story (Disc 1) (Track 2)"} {
		if _, err := reviewPart(&cm.Entry{}, name, 1, 2); err == nil {
			t.Fatal(name)
		}
	}
}
