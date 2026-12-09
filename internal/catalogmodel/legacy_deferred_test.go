package catalogmodel

import (
	"bytes"
	"slices"
	"testing"

	"rommeta/internal/catalogyaml"
)

func TestDeferredDiscInventory(t *testing.T) {
	const key = "Orbit (Disc 3)"
	const body = `title: Orbit
default_release: Orbit (Disc 3)
owner: {rating: 9}
releases:
  Orbit (Disc 3): {authority: {entry_name: Orbit, serial: '0003'}, custom: [42]}
  first: {}
  second: {}
disc_sets:
  Original:
    discs: [{number: 1, preferred: first}, {number: 2, preferred: second}]
variants:
  fan: {kind: translation, based_on: Orbit (Disc 3)}
sources:
  provider:
    matches: [{release: Orbit (Disc 3), title: Third}]
`
	c := legacyCard(t, body, "items: [{release: Orbit (Disc 3), file: {name: third.bin}}]\n")
	holds := slices.Clone(c.Holds)
	if _, err := PreviewV2(c, nil); err == nil {
		t.Fatal("strict migration accepted deferred disc")
	}
	resolved, err := c.WithDeferredDiscs()
	if err != nil {
		t.Fatal(err)
	}
	v, err := PreviewV2(resolved, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{v}); err != nil {
		t.Fatal(err)
	}
	if !v.HasDeferredDiscs() || !v.HasDeferredDefault() || len(v.Game.Discs) != 3 || v.Game.Discs[key].Hold != legacyDiscHold || v.Game.Discs[key].Authority["serial"].Value != "0003" {
		t.Fatal("lost physical disc or review status")
	}
	n := v.Game.Extra["migration_review"]
	if catalogyaml.Scalar(catalogyaml.Value(&n, "default_release")) != key || len(v.DeferredDiscReasons()) != 2 {
		t.Fatal("missing review provenance")
	}
	if _, _, ok := v.Default(); ok {
		t.Fatal("an unrelated singleton replaced the deferred default")
	}
	rels := v.Game.Editions["base"].Releases
	if len(rels) != 1 || len(rels["Original"].DiscSet.Discs) != 2 || v.Fingerprints.Items[0].Disc != key || v.Game.Variants["fan"].BasedOn.Disc != key || v.Game.Sources["provider"].Matches[0].Targets[0].Disc != key {
		t.Fatal("lost disc links or changed membership")
	}
	raw, _ := v.OriginalDocuments()
	if !bytes.Contains(raw, []byte("custom:")) || !bytes.Contains(raw, []byte("rating: 9")) || c.HasDeferredDiscs() || !slices.Equal(c.Holds, holds) {
		t.Fatal("lost extensions or mutated input")
	}
	rels["Original"].DiscSet.Discs[1].Disc = key
	if err := Validate([]*Card{v}); err == nil {
		t.Fatal("held disc entered a playable set")
	}
}

func TestDeferredDiscDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"disc only", "releases: {'Orbit (Disc 3)': {}}", ""},
		{"resolved", "default_release: playable\nreleases: {playable: {}, 'Orbit (Disc 3)': {}}", "playable"},
		{"shared", `default_release: common
releases: {common: {}, original: {}, revised: {}}
disc_sets:
  A:
    discs: [{number: 1, preferred: common}, {number: 2, preferred: original}]
  B:
    discs: [{number: 1, preferred: common}, {number: 2, preferred: revised}]`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := legacyCard(t, "title: Orbit\n"+tc.body+"\n", "")
			next, err := c.WithDeferredDiscs()
			if err != nil {
				t.Fatal(err)
			}
			v, err := PreviewV2(next, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, key, ok := v.Default(); key != tc.want || ok != (tc.want != "") || !v.HasDeferredDiscs() || len(v.DeferredDiscReasons()) != len(c.Holds) {
				t.Fatal(key, ok)
			}
			if _, err := v.WithDeferredDiscs(); err == nil {
				t.Fatal("deferred a native card twice")
			}
		})
	}
}

func TestDeferredDiscsRefuseUnrelatedHolds(t *testing.T) {
	for _, body := range []string{
		"releases: {ordinary: {}}",
		"releases: {'Orbit (Disc 3)': {hold: owner}}",
		"releases: {'Orbit (Disc 3)': {}}\nmigration_review: custom",
		"releases: {'Orbit (Disc 3)': {}}\ndefault_release: missing",
		"releases: {'Orbit (Disc 3)': {}}\ndefault_release: [invalid]",
		"releases: {'Orbit (Disc 3)': {}}\nsources: {p: {matches: [{release: unknown}]}}",
		"releases: {'Orbit (Disc 3)': {}, one: {}}\ndisc_sets: {broken: {discs: [{number: 1, preferred: one}]}}",
	} {
		c := legacyCard(t, "title: Orbit\n"+body+"\n", "")
		if _, err := c.WithDeferredDiscs(); err == nil {
			t.Fatalf("unexpected deferral: %s", body)
		}
	}
}

func TestReservedDeferredSource(t *testing.T) {
	const card = "title: Orbit\nreleases: {ok: {}}\n"
	forged := legacyCard(t, card+"migration_review: {source: deferred-discs-v1}\n", "")
	if _, err := PreviewV2(forged, nil); err == nil {
		t.Fatal("owner extension silently acquired migration semantics")
	}
	unrelated := legacyCard(t, card+"migration_review: {source: private}\n", "")
	v, err := PreviewV2(unrelated, nil)
	if err != nil || v.HasDeferredDiscs() || v.HasDeferredDefault() {
		t.Fatal("unrelated extension was reinterpreted", err)
	}
}
