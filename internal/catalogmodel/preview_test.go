package catalogmodel

import (
	"bytes"
	"strings"
	"testing"
)

func TestPreviewV2RebindsOnlyReviewedOwners(t *testing.T) {
	const game = `title: Orbit
default_release: Plus
owner: {note: keep}
releases:
  Original: {authority: {source: no-intro, entry_id: "0001"}}
  Plus: {authority: {source: no-intro, entry_id: "0001"}, custom: [42]}
variants:
  fan: {kind: translation, based_on: Plus, source: {base_binary_identity: not-proven-by-base-hash}}
  mod: {kind: hack, based_on: fan}
  free: {kind: hack}
sources:
  openvgdb:
    matches:
      - {title: general}
      - releases: [{release: Plus, region: USA, openvgdb_rom: {id: 42}}, Original]
      - release: Plus
        releases: [Plus]
`
	const fp = `format_note: keep
roms:
  - {release: Plus, file: {name: plus.bin, size: 10, sha1: '1111111111111111111111111111111111111111'}}
  - {variant: fan, file: {size: 12, sha1: '2222222222222222222222222222222222222222'}}
`
	c := legacyCard(t, game, fp)
	p := []EditionPlacement{{From: c.Folder, Game: c.Folder, Edition: "expanded", Title: "Orbit Plus", Releases: []string{"Plus"}}, {From: c.Folder, Game: c.Folder, Edition: "original"}}
	v, err := PreviewV2(c, p)
	if err != nil {
		t.Fatal(err)
	}
	ed, k, ok := v.Default()
	if !ok || ed != "expanded" || k != "Plus" || v.Game.Editions["original"].Releases["Original"] == nil || v.Game.Editions[ed].Releases[k].Authority["entry_id"].Value != "0001" {
		t.Fatal(ed, k, v.Game)
	}
	if v.Fingerprints.Items[0].Edition != ed || v.Fingerprints.Items[1].Variant != "fan" || v.Fingerprints.Extra["format_note"].Value != "keep" {
		t.Fatal(v.Fingerprints)
	}
	b, err := v.Game.VariantBase("mod")
	if err != nil || b.Edition != ed || b.Release != k || v.Game.Variants["mod"].BasedOn.Variant != "fan" || v.Game.Variants["free"].BasedOn != nil {
		t.Fatal(b, err)
	}
	ms := v.Game.Sources["openvgdb"].Matches
	if len(ms) != 4 || len(ms[0].Targets) != 0 || ms[1].Targets[0] != b || ms[1].TargetEvidence["region"].Value != "USA" || ms[2].Targets[0].Edition != "original" || len(ms[3].Targets) != 1 || ms[3].Targets[0] != b {
		t.Fatal(ms)
	}
	if c.Version != 1 || c.Game.Variants["fan"].BasedOn.Edition != "base" || c.Game.Editions["base"].Releases[k] == nil || c.Game.Sources["openvgdb"].Matches[1].Targets[0].Edition != "base" || c.Fingerprints.Items[0].Edition != "base" {
		t.Fatal("preview mutated input")
	}
	a, f := v.OriginalDocuments()
	again, err := PreviewV2(c, p)
	if err != nil {
		t.Fatal(err)
	}
	a2, f2 := again.OriginalDocuments()
	if !bytes.Equal(a, a2) || !bytes.Equal(f, f2) || !bytes.Contains(a, []byte("not-proven-by-base-hash")) || !bytes.Contains(a, []byte("custom:")) {
		t.Fatal(string(a))
	}
}

func TestPreviewV2KeepsDiscSeparateFromSet(t *testing.T) {
	c := legacyCard(t, `title: Orbit
default_release: first
releases: {Orbit: {}, first: {}, last: {}}
disc_sets:
  Orbit:
    discs: [{number: 0, preferred: first}, {number: 1, preferred: last}]
variants: {fan: {kind: translation, based_on: first}}
sources:
  provider:
    matches: [{release: Orbit}, {release: first}]
`, "items: [{release: first, file: {name: first.bin}}]\n")
	v, err := PreviewV2(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	ed, k, ok := v.Default()
	if !ok || k != "Orbit (set 2)" || v.Game.Editions[ed].Releases[k].DiscSet.Boot != nil {
		t.Fatal(ed, k)
	}
	m := v.Game.Sources["provider"].Matches
	if m[0].Targets[0].Release != "Orbit" || m[1].Targets[0].Disc != "first" || v.Fingerprints.Items[0].Disc != "first" || v.Game.Variants["fan"].BasedOn.Disc != "first" {
		t.Fatal(m)
	}
}

func TestPreviewV2RefusesLoss(t *testing.T) {
	for _, s := range []string{
		"default_release: stale\nreleases: {kept: {}}",
		"releases: {'Game (Disc 1)': {}}",
		"releases: {kept: {}}\nsources: {p: {matches: [{releases: [kept, gone]}]}}",
		"releases: {kept: {legacy_keys: [opaque]}}",
	} {
		c := legacyCard(t, "title: Orbit\n"+s+"\n", "")
		if got, err := PreviewV2(c, nil); err == nil || got != nil {
			t.Fatal(s)
		}
	}
	c := legacyCard(t, "title: Orbit\ndefault_release: x\nreleases: {x: {}, y: {}, z: {}}\n", "")
	for _, bad := range [][]string{{"missing"}, {"x", "x"}, {"x", "y", "z"}, {}} {
		if _, err := PreviewV2(c, []EditionPlacement{{From: c.Folder, Game: c.Folder, Edition: "plus", Releases: bad}}); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := PreviewV2(c, []EditionPlacement{{From: c.Folder, Game: c.Folder, Edition: "x"}}); err == nil || !strings.Contains(err.Error(), "media") {
		t.Fatal(err)
	}
}
