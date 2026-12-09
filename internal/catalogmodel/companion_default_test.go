package catalogmodel

import (
	"fmt"
	"testing"
)

func TestSingletonCompanionDefaultProvenance(t *testing.T) {
	for _, tc := range []struct {
		key, def, extra, other string
		held                   bool
	}{
		{"side", "side", "", "", false},
		{"Story (Disc 2)", "Story (Disc 2)", "", "", false},
		{"side", "missing", "", "", true},
		{"side", "side", "legacy_default_release: occupied", "", true},
		{"side", "side", "", ", playable: {}", true},
		{"side", "side", "", ", 'other (Disc 3)': {}", true},
	} {
		t.Run(tc.key+tc.def+tc.extra+tc.other, func(t *testing.T) {
			c := legacyCard(t, fmt.Sprintf("title: Extra\nreleases: {%q: {}%s}\ndefault_release: %q\n%s\n", tc.key, tc.other, tc.def, tc.extra), fmt.Sprintf("items: [{release: %q, file: {name: side.bin}}]\n", tc.key))
			owner, err := Decode("Main", []byte(fmt.Sprintf(`title: Main
releases: {one: {}}
disc_sets:
  pair:
    discs:
      - {number: 1, preferred: one}
      - {number: 2, card: Example, preferred: %q}
`, tc.key)), nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := c.Game.Extra["legacy_default_release"]; ok && tc.extra == "" {
				t.Fatal("unverified slot")
			}
			for range 2 {
				if err := resolveLegacyCompanions([]*Card{c, owner}); err != nil {
					t.Fatal(err)
				}
			}
			next, err := PreviewV2(c, nil)
			if tc.held {
				if err == nil || len(c.Holds) == 0 {
					t.Fatal("unexpected conversion")
				}
				return
			}
			if err != nil {
				t.Fatal(c.Holds, err)
			}
			if _, _, ok := next.Default(); ok || len(next.Game.Editions) != 0 || next.Game.Extra["legacy_default_release"].Value != tc.key || next.Fingerprints.Items[0].Disc != tc.key {
				t.Fatal(next.Game)
			}
			if err := Validate([]*Card{owner, next}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
