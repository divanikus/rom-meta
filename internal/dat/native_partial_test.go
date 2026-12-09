package dat

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

const partialRow = `  - game: Story
    source_sha256: %s
    confirmed: true
    remaining_discs: [Other (Disc 1), Other (Disc 2)]
    sets:
      - name: Complete
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (Disc 1)}
          - {number: 2, disc: Story (Disc 2)}
`

func partialFixture(t *testing.T, def string) (*cm.Card, *cm.Card) {
	t.Helper()
	c := assemblyPair(t, "Story (Disc 1)", "Story (Disc 2)", func(g, f string) (string, string) {
		g = strings.Replace(g, "default_release: Story (Disc 1)", "default_release: "+def, 1)
		return g + `  Other (Disc 1): {owner: retained}
  Other (Disc 2): {}
variants:
  translated: {kind: translation, based_on: Other (Disc 1)}
sources:
  sample:
    matches: [{release: Other (Disc 2), title: Second}]
`, f + "  - release: Other (Disc 2)\n    file: {name: other.bin}\n"
	})
	return c, deferredNativeInput(t, c)
}

func TestNativePartialDefaultsAndReplay(t *testing.T) {
	for _, def := range []string{"Story (Disc 1)", "Other (Disc 2)"} {
		t.Run(def, func(t *testing.T) {
			_, original := partialFixture(t, def)
			form := fmt.Sprintf("platform: Console\ndisc_sets:\n"+partialRow, reviewSource(original))
			changed, ops, err := ProjectReviewedDiscs("Console", []*cm.Card{original}, []byte(form))
			if err != nil || len(ops) != 1 || len(changed) != 1 {
				t.Fatal(err, ops)
			}
			next := changed[0]
			if err := ValidatePartialReview(original, next); err != nil {
				t.Fatal(err)
			}
			if err := ValidatePartialReview(next, original); err == nil {
				t.Fatal("accepted inverse as a forward edit")
			}
			if err := ValidatePartialReview(next, next); err == nil {
				t.Fatal("accepted no-op")
			}
			_, fp := original.OriginalDocuments()
			game, gotFP := next.OriginalDocuments()
			if !bytes.Equal(fp, gotFP) || !next.DeferredFragment("Other (Disc 1)") || !next.DeferredFragment("Other (Disc 2)") || next.DeferredFragment("Story (Disc 1)") || !original.DeferredFragment("Story (Disc 1)") {
				t.Fatal("changed register or wrong holds")
			}
			if next.Game.Discs["Other (Disc 1)"].Extra["owner"].Value != "retained" || next.Game.Variants["translated"].BasedOn.Disc != "Other (Disc 1)" || next.Game.Sources["sample"].Matches[0].Targets[0].Disc != "Other (Disc 2)" {
				t.Fatal("lost unrelated metadata or links")
			}
			for _, reason := range next.DeferredDiscReasons() {
				if !slices.Contains(original.DeferredDiscReasons(), reason) || !strings.Contains(reason, "Other") {
					t.Fatal(reason)
				}
			}
			_, name, selected := next.Default()
			if def == "Other (Disc 2)" {
				if selected || !next.HasDeferredDefault() || len(next.DeferredDiscReasons()) != 3 {
					t.Fatal("pending default was promoted", name)
				}
			} else if !selected || name != "Complete" || next.HasDeferredDefault() || len(next.DeferredDiscReasons()) != 2 {
				t.Fatal("lost resolved default", name)
			}
			forged, err := cm.Decode("Story", bytes.Replace(game, []byte("retained"), []byte("corrupted"), 1), gotFP)
			if err != nil || ValidatePartialReview(original, forged) == nil {
				t.Fatal("accepted metadata drift", err)
			}
			if _, _, err := ProjectReviewedDiscs("Console", changed, []byte(form)); err == nil {
				t.Fatal("stale form reused")
			}
			last := strings.ReplaceAll(strings.ReplaceAll(form, "Story (Disc", "Other (Disc"), "Complete", "Another")
			last = strings.Replace(last, "    remaining_discs: [Other (Disc 1), Other (Disc 2)]\n", "", 1)
			last = strings.Replace(last, reviewSource(original), reviewSource(next), 1)
			resolved, _, err := ProjectReviewedDiscs("Console", changed, []byte(last))
			if err != nil || resolved[0].HasDeferredDiscs() || len(resolved[0].Game.Editions["base"].Releases) != 2 {
				t.Fatal(err)
			}
			want := "Complete"
			if def == "Other (Disc 2)" {
				want = "Another"
			}
			if _, k, ok := resolved[0].Default(); !ok || k != want {
				t.Fatal(k)
			}
		})
	}
}

func TestNativePartialStrictRemainder(t *testing.T) {
	old, original := partialFixture(t, "Story (Disc 1)")
	if _, err := loadDiscDecisions(t, fmt.Sprintf(partialRow, reviewSource(old)), old); err == nil {
		t.Fatal("migration accepted native remainder")
	}
	form := fmt.Sprintf("platform: Console\ndisc_sets:\n"+partialRow, reviewSource(original))
	for _, tc := range [][2]string{
		{"    remaining_discs: [Other (Disc 1), Other (Disc 2)]\n", ""},
		{"[Other (Disc 1), Other (Disc 2)]", "[]"},
		{"[Other (Disc 1), Other (Disc 2)]", "null"},
		{"Other (Disc 2)", "Other (Disc 1)"},
		{"Other (Disc 2)", "Story (Disc 1)"},
		{"Other (Disc 2)", "Unknown"},
		{", Other (Disc 2)", ""},
		{"    sets:", "    standalone: [Other (Disc 2)]\n    sets:"},
		{"    sets:", "    default_release: Missing\n    sets:"},
		{"number: 1", "number: 1, main: true"},
		{"number: 1", "number: 1, card: Other, source_sha256: abc"},
		{"number: 1", "number: 1, alternatives: [Other (Disc 1)]"},
		{"number: 1", "number: 2"},
		{"expected_discs: 2", "expected_discs: 2\n        boot: 1"},
		{"confirmed: true", "confirmed: false"},
	} {
		bad := strings.Replace(form, tc[0], tc[1], 1)
		if _, _, err := ProjectReviewedDiscs("Console", []*cm.Card{original}, []byte(bad)); err == nil || bad == form {
			t.Fatal("unsafe form", bad)
		}
	}
}

func TestNativePartialReviewedSharedDefault(t *testing.T) {
	_, original := partialFixture(t, "Story (Disc 1)")
	form := fmt.Sprintf("platform: Console\ndisc_sets:\n"+partialRow, reviewSource(original))
	form = strings.Replace(form, "[Other (Disc 1), Other (Disc 2)]", "[Other (Disc 1)]", 1) + `      - name: Revised
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (Disc 1)}
          - {number: 2, disc: Other (Disc 2)}
`
	if _, _, err := ProjectReviewedDiscs("Console", []*cm.Card{original}, []byte(form)); err == nil {
		t.Fatal("ambiguous default chosen silently")
	}
	form = strings.Replace(form, "    sets:", "    default_release: Revised\n    sets:", 1)
	changed, ops, err := ProjectReviewedDiscs("Console", []*cm.Card{original}, []byte(form))
	if err != nil || len(ops) != 3 {
		t.Fatal(err, ops)
	}
	if _, name, ok := changed[0].Default(); !ok || name != "Revised" || changed[0].HasDeferredDefault() {
		t.Fatal("invalid default", name)
	}
	if err := ValidatePartialReview(original, changed[0]); err != nil {
		t.Fatal(err)
	}
}
