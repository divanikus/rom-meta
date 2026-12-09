package dat

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

func pressingTracksFixture(t *testing.T, edit func(string, string) (string, string)) *cm.Card {
	t.Helper()
	return pressingFixture(t, func(g, _ string) (string, string) {
		fp := "items:\n"
		for i, rec := range []struct{ owner, hashes string }{
			{pressingMain, "ab"}, {pressingAlt, "Ac"}, {pressingTwo, "d"}, {"Demo", "bc"},
		} {
			fp += fmt.Sprintf("  - {release: %q, file: {name: sheet.CUE, sha1: '%040x'}}\n", rec.owner, i+1)
			for j, h := range rec.hashes {
				fp += fmt.Sprintf("  - {release: %q, file: {name: track%d.bin, size: 2352, sha1: '%s'}}\n", rec.owner, j+1, strings.Repeat(string(h), 40))
			}
		}
		if edit != nil {
			return edit(g, fp)
		}
		return g, fp
	}, "Demo")
}

func TestMigrationAlternativeFullTracks(t *testing.T) {
	c := pressingTracksFixture(t, nil)
	unique := uniqueDiscPayloads(c)
	if unique[pressingMain] || unique[pressingAlt] {
		t.Fatal("fixture unexpectedly has a unique track")
	}
	row := pressingRow(t, c, testSubtitleSat)
	if bool(row.Confirmed) || !strings.Contains(row.Reason, "complete track list") || !slices.Equal(row.AddAlternatives, []reviewAlternative{{pressingSet, 1, pressingAlt}}) {
		t.Fatal(row)
	}
	next, ds, err := resolveDiscReview(c, row)
	if err != nil || len(ds) != 1 || ds[0].Status != "extended" || len(ds[0].Members) != 1 || ds[0].Members[0].Evidence != pressingTrackEvidence {
		t.Fatal(ds, err)
	}
	native, err := cm.PreviewV2(next, nil)
	if err != nil {
		t.Fatal(err)
	}
	slot := native.Game.Editions["base"].Releases[pressingSet].DiscSet.Discs[0]
	if slot.Disc != pressingMain || !slices.Equal(slot.Alternatives, []string{pressingAlt}) || len(native.Fingerprints.Items) != len(c.Fingerprints.Items) {
		t.Fatal(slot)
	}
	if _, again, err := ReplayReviewedDiscs(c, native); err != nil || len(again) != 1 || len(again[0].Members) != 1 || again[0].Members[0].Evidence != pressingTrackEvidence {
		t.Fatal(again, err)
	}
	// The decision cannot be replayed against a different, colliding inventory.
	collided := pressingTracksFixture(t, func(g, f string) (string, string) {
		return g, strings.Replace(f, strings.Repeat("c", 40), strings.Repeat("B", 40), 1)
	})
	if _, _, err := ReplayReviewedDiscs(collided, native); err == nil {
		t.Fatal("accepted replay with indistinguishable payloads")
	}
}

func TestMigrationAlternativeTrackGuards(t *testing.T) {
	a, b, c := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	for _, tc := range []struct{ name, from, to string }{
		{"same payload different CUE", c, strings.ToUpper(b)},
		{"release collision", a, c},
		{"inconsistent size", "size: 2352", "size: 2353"},
		{"zero size", "size: 2352", "size: 0"},
		{"wrong size type", "size: 2352", "size: '2352'"},
		{"one payload", "track1.bin", "track1.cue"},
		{"no size", "size: 2352, ", ""},
		{"bad hash", b, strings.Repeat("z", 40)},
		{"placeholder", b, strings.Repeat("0", 40)},
		{"unsupported payload", "track1.bin", "track1.txt"},
		{"typed digest", "name: track1.bin", "name: track1.bin, kind: unknown"},
		{"partial competitor", "release: \"Demo\", file: {name: track2.bin, size: 2352, sha1: '" + c + "'}", "release: \"Demo\", file: {name: track2.bin}"},
		{"incompatible series", "serial: XYZ", "serial: YZX"},
		{"version drift", "version: '1.001'", "version: '1.002'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := pressingTracksFixture(t, func(g, f string) (string, string) {
				if !strings.Contains(g+f, tc.from) {
					t.Fatal("invalid fixture")
				}
				return strings.Replace(g, tc.from, tc.to, 1), strings.Replace(f, tc.from, tc.to, 1)
			})
			if row := pressingRow(t, card, testSubtitleSat); len(row.AddAlternatives) > 0 {
				t.Fatal(row)
			}
			if _, _, err := resolveDiscReview(card, discReview{AddAlternatives: []reviewAlternative{{pressingSet, 1, pressingAlt}}}); err == nil {
				t.Fatal("manual review bypassed guard")
			}
		})
	}
}

func TestMigrationAlternativeTrackMultiplicityAndOwners(t *testing.T) {
	c := pressingTracksFixture(t, nil)
	// Reordering two tracks cannot hide a collision with a different owner.
	var a, b cm.Fingerprint
	for _, f := range c.Fingerprints.Items {
		if f.Disc != pressingMain {
			continue
		}
		file := f.Extra["file"]
		switch catalogyaml.Scalar(catalogyaml.Value(&file, "name")) {
		case "track1.bin":
			a = f
		case "track2.bin":
			b = f
		}
	}
	c.Game.Variants = map[string]*cm.Variant{"fan": {}}
	if distinctPressingTracks(c, pressingMain, pressingAlt) {
		t.Fatal("missing variant evidence")
	}
	a.Disc, b.Disc = "", ""
	a.Variant, b.Variant = "fan", "fan"
	c.Fingerprints.Items = append(c.Fingerprints.Items, b, a)
	if distinctPressingTracks(c, pressingMain, pressingAlt) {
		t.Fatal("variant collision")
	}
	c = pressingTracksFixture(t, func(g, f string) (string, string) {
		return g, strings.Replace(f, strings.Repeat("c", 40), strings.Repeat("B", 40), 1)
	})
	if distinctPressingTracks(c, pressingMain, pressingAlt) {
		t.Fatal("collision")
	}
	a.Disc, a.Variant = pressingMain, ""
	c.Fingerprints.Items = append(c.Fingerprints.Items, a)
	if !distinctPressingTracks(c, pressingMain, pressingAlt) {
		t.Fatal("repeated track was discarded")
	}
}
