package dat

import (
	"fmt"
	cm "rommeta/internal/catalogmodel"
	"strings"
	"testing"
)

func TestNativeStandaloneBonus(t *testing.T) {
	const key = "Story (USA) (Bonus Disc)"
	for _, tc := range []struct{ name, game string }{
		{"exact", mainGame},
		{"authority", strings.Replace(mainGame, "entry_name: "+key, "entry_name: Wrong", 1)},
		{"other source", strings.Replace(mainGame, "source: redump, entry_name: "+key, "source: other, entry_name: "+key, 1)},
		{"number", strings.Replace(mainGame, key+":\n", key+":\n    tags: [Disc 1 of 2]\n", 1)},
		{"install", strings.Replace(mainGame, key+":\n", key+":\n    tags: [Install Disc]\n", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := mainFixture(t, tc.game, mainFP)
			if _, _, err := resolveDiscReview(raw, discReview{Standalone: []string{key}}); err == nil {
				t.Fatal("legacy unnumbered bonus accepted")
			}
			c := deferredNativeInput(t, raw)
			form := fmt.Sprintf("platform: Console\ndisc_sets:\n  - game: Story\n    source_sha256: %s\n    confirmed: true\n    standalone: [%s]\n", reviewSource(c), key)
			changed, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(form))
			if tc.name != "exact" {
				if err == nil {
					t.Fatal("conflicting bonus accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			next := changed[0]
			if next.HasDeferredDiscs() || next.Game.Editions["base"].DefaultRelease != "Story (USA)" || next.Fingerprints.Items[1].Release != key || next.Fingerprints.Items[1].Disc != "" {
				t.Fatal("unexpected bonus projection")
			}
		})
	}
}
