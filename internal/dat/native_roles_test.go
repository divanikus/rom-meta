package dat

import (
	"fmt"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestReviewedNativeStandaloneRoles(t *testing.T) {
	for _, marker := range []string{"(Movie Disc)", "(Trailer Disc)", "(Install Disc)", "(Install Disc) (Rev 1)", "(Game Disc)", "(Disc 1) (Movie Disc)", "(Trailer Disc) (Rev 1)"} {
		t.Run(marker, func(t *testing.T) {
			key := "Story (USA) " + marker
			change := func(s string) string { return strings.ReplaceAll(s, "(Bonus Disc)", marker) }
			raw, _ := mainFixture(t, change(mainGame), change(mainFP))
			if _, _, err := resolveDiscReview(raw, discReview{Standalone: []string{key}}); err == nil && !strings.HasPrefix(marker, "(Disc 1)") {
				t.Fatal("legacy role promotion")
			}
			c := deferredNativeInput(t, raw)
			form := fmt.Sprintf("platform: Console\ndisc_sets:\n  - game: Story\n    source_sha256: %s\n    confirmed: true\n    standalone: [%s]\n", reviewSource(c), key)
			changed, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(form))
			if marker == "(Game Disc)" || strings.HasPrefix(marker, "(Disc 1)") || marker == "(Trailer Disc) (Rev 1)" {
				if err == nil {
					t.Fatal("conflicting standalone role")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if changed[0].Fingerprints.Items[1].Release != key || changed[0].HasDeferredDiscs() {
				t.Fatal("standalone release lost")
			}
		})
	}
}

func TestNativeOptionalTitleUpdate(t *testing.T) {
	change := func(s string) string {
		return strings.ReplaceAll(s, "(Bonus Disc)", "(Disc 2) (Kinect Sensor Taiou Title Update Disc)")
	}
	raw, _ := mainFixture(t, change(mainGame), change(mainFP))
	c := deferredNativeInput(t, raw)
	form := "platform: Console\ndisc_sets:\n" + fmt.Sprintf(change(mainRow), reviewSource(c))
	if supplementRole(raw, "Story (USA)", "Story (USA) (Disc 2) (Kinect Sensor Taiou Title Update Disc)") != "" {
		t.Fatal("legacy update inferred")
	}
	cards, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(form))
	if err != nil {
		t.Fatal(err)
	}
	ds := cards[0].Game.Editions["base"].Releases["Story (USA) (set 2)"].DiscSet
	if !ds.Discs[1].Optional || ds.Discs[1].Role != "update" || ds.Discs[0].Role != "game" {
		t.Fatal(ds)
	}
	if _, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(strings.Replace(form, "optional: true", "optional: false", 1))); err == nil {
		t.Fatal("mandatory update accepted")
	}
}

func TestNativeTrackEvidenceWithCHDVariant(t *testing.T) {
	raw := pressingTracksFixture(t, func(g, f string) (string, string) {
		return g + "variants:\n  patch: {kind: translation, based_on: Demo}\n", f + "  - {variant: patch, file: {kind: chd-combined-sha1, sha1: '" + strings.Repeat("a", 40) + "'}}\n"
	})
	if distinctPressingTracks(raw, pressingMain, pressingAlt) {
		t.Fatal("legacy behavior changed")
	}
	c, err := cm.ReviewInventory(deferredNativeInput(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if !distinctPressingTracks(c, pressingMain, pressingAlt) {
		t.Fatal("complete CHD variant confused with a track")
	}
	items := c.Fingerprints.Items
	track := items[1]
	track.Disc, track.Variant = "", "patch"
	for _, extra := range []cm.Fingerprint{track, items[len(items)-1]} {
		c.Fingerprints.Items = append(items, extra)
		if distinctPressingTracks(c, pressingMain, pressingAlt) {
			t.Fatal("mixed or repeated evidence accepted")
		}
	}
}

func TestNativeExplicitMatrixFamily(t *testing.T) {
	for _, extra := range []string{"Orbit (Japan) (Disc 1)", "Orbit (Japan) (Disc 1) (9M)"} {
		raw := pressingFixture(t, func(g, f string) (string, string) {
			return g + fmt.Sprintf("  Other:\n    discs:\n      - {number: 1, preferred: %q}\n      - {number: 2, preferred: %q}\n", extra, pressingTwo), f
		}, extra)
		c := deferredNativeInput(t, raw)
		inv, err := cm.ReviewInventory(c)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pressingTarget(inv, pressingAlt, uniqueDiscPayloads(inv), nil); err == nil {
			t.Fatal("implicit choice")
		}
		form := fmt.Sprintf("platform: Console\ndisc_sets:\n  - game: Orbit\n    source_sha256: %s\n    confirmed: true\n    add_alternatives:\n      - {set: %q, number: 1, disc: %q}\n", reviewSource(c), pressingSet, pressingAlt)
		if _, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(strings.Replace(form, pressingSet+"\"", "Other\"", 1))); err == nil {
			t.Fatal("wrong owner")
		}
		cards, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(form))
		if strings.HasSuffix(extra, "(9M)") {
			if err == nil {
				t.Fatal("multiple matrix families")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		rels := cards[0].Game.Editions["base"].Releases
		if len(rels["Other"].DiscSet.Discs[0].Alternatives) != 0 || len(rels[pressingSet].DiscSet.Discs[0].Alternatives) != 1 {
			t.Fatal("wrong matrix assignment")
		}
	}
}

func TestReviewedNativeInstallPair(t *testing.T) {
	const stem = "Story (USA)"
	const game = stem + " (Game Disc)"
	const data = stem + " (Data Install Senyou Disc)"
	change := strings.NewReplacer(stem+" (Bonus Disc)", game, stem, data)
	doc := change.Replace(mainGame)
	for _, tc := range []struct{ name, doc string }{
		{"exact", doc},
		{"authority", strings.Replace(doc, "entry_name: "+data, "entry_name: Wrong", 1)},
		{"version", strings.Replace(doc, "serial: S-12", "version: '2', serial: S-12", 1)},
		{"region", strings.Replace(doc, "regions: [USA]", "regions: [Europe]", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := mainFixture(t, tc.doc, change.Replace(mainFP))
			c := deferredNativeInput(t, raw)
			form := fmt.Sprintf("platform: Console\ndisc_sets:\n  - game: Story\n    source_sha256: %s\n    confirmed: true\n    sets:\n      - name: %s\n        expected_discs: 2\n        discs:\n          - {number: 1, disc: %s}\n          - {number: 2, disc: %s}\n", reviewSource(c), stem, game, data)
			project := func(s string) ([]*cm.Card, error) {
				cards, _, err := ProjectReviewedDiscs("Console", []*cm.Card{c}, []byte(s))
				return cards, err
			}
			changed, err := project(form)
			if tc.name != "exact" {
				if err == nil {
					t.Fatal("accepted conflicting data")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			next := changed[0]
			ed := next.Game.Editions["base"]
			if ed.DefaultRelease != stem || ed.Releases[data] != nil || next.HasDeferredDiscs() || next.Fingerprints.Items[0].Disc != data || next.Game.Variants["translated"].BasedOn.Disc != data || next.Game.Sources["sample"].Matches[0].Targets[0].Disc != data {
				t.Fatal("lost install references")
			}
			ds := ed.Releases[stem].DiscSet
			if ds.Boot != nil || ds.Discs[0].Role != "game" || ds.Discs[1].Role != "install" || ds.Discs[1].Optional {
				t.Fatalf("incorrect roles %+v", ds)
			}
			for _, bad := range []string{strings.Replace(form, "number: 2", "number: 2, optional: true", 1), strings.Replace(form, "expected_discs: 2", "expected_discs: 2\n        boot: 2", 1), strings.NewReplacer(game, data, data, game).Replace(form), strings.Replace(form, game, "Other (Game Disc)", 1), strings.Replace(form, "confirmed: true", "confirmed: false", 1)} {
				if _, err := project(bad); err == nil {
					t.Fatalf("accepted unsafe decision %s", bad)
				}
			}
		})
	}
}
