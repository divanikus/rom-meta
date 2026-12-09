package catalogmodel

import (
	"strings"
	"testing"
)

func TestPreviewV2RequiresReviewForLossyLegacyShapes(t *testing.T) {
	for _, tc := range []struct{ path, body, fp string }{
		{"releases.a.regions", "releases: {a: {regions: {USA: true}}}", ""},
		{"releases.a.aliases", "releases: {a: {aliases: [old, {name: other}]}}", ""},
		{"releases.a.title", "releases: {a: {title: [unexpected]}}", ""},
		{"releases.a.status", "releases: {a: {status: {code: 1}}}", ""},
		{"releases.a.revision", "releases: {a: {revision: [1, 2]}}", ""},
		{"releases.a.languages", "releases: {a: {languages: [en, null]}}", ""},
		{"releases.a.mame", "releases: {a: {mame: board}}", ""},
		{"game.yaml.scummvm", "scummvm: [quest]\nreleases: {a: {}}", ""},
		{"variants.fan.languages", "releases: {a: {}}\nvariants: {fan: {kind: translation, languages: [en, [ru]]}}", ""},
		{"variants.fan.version", "releases: {a: {}}\nvariants: {fan: {kind: hack, version: {major: 1}}}", ""},
		{"disc_sets.pair.discs[0].label", "releases: {a: {}, b: {}}\ndisc_sets: {pair: {discs: [{number: 1, preferred: a, label: [I]}, {number: 2, preferred: b}]}}", ""},
		{"disc_sets.pair.discs[1].optional", "releases: {a: {}, b: {}}\ndisc_sets: {pair: {discs: [{number: 1, preferred: a}, {number: 2, preferred: b, optional: true}]}}", ""},
		{"fingerprints.yaml.roms[0].id", "releases: {a: {}}", "roms: [{id: {owner: a}, release: a, file: {name: a.bin}}]\n"},
		{"fingerprints.yaml.items[0].variant", "releases: {a: {}}", "items: [{release: a, variant: [b], file: {name: a.bin}}]\n"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			// The existing reader remains permissive; only a rewrite risks losing evidence.
			c := legacyCard(t, "title: Orbit\n"+tc.body+"\n", tc.fp)
			got, err := PreviewV2(c, nil)
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.path) || !strings.Contains(err.Error(), "review") {
				t.Fatal(got, err)
			}
		})
	}
}

func TestPreviewV2PreservesLegacyScalarForms(t *testing.T) {
	c := legacyCard(t, "title: 1942\nreleases: {a: {aliases: old, regions: Japan, languages: [ja, en], revision: 1.0, mame: {board: {id: 42}}, custom: [a, {nested: true}]}}\nvariants: {fan: {kind: translation, version: 2, languages: ru}}\n", "items: [{id: 7, release: a, file: {name: a.bin}}]\n")
	v, err := PreviewV2(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := v.Game.Editions["base"].Releases["a"]
	fan := v.Game.Variants["fan"]
	if v.Game.Title != "1942" || r.Revision != "1.0" || strings.Join(r.Aliases, ",") != "old" || strings.Join(r.Regions, ",") != "Japan" || strings.Join(r.Languages, ",") != "ja,en" || r.MAME.Extra["board"].Content[1].Value != "42" || len(r.Extra["custom"].Content) != 2 || fan.Version != "2" || strings.Join(fan.Languages, ",") != "ru" || v.Fingerprints.Items[0].ID != "7" {
		t.Fatal(v.Game, r, fan)
	}
}
