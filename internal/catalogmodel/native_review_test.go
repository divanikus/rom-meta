package catalogmodel

import (
	"bytes"
	"strings"
	"testing"
)

func nativePending(t *testing.T, game, fp string) *Card {
	t.Helper()
	v, err := legacyCard(t, game, fp).WithDeferredDiscs()
	if err != nil {
		t.Fatal(err)
	}
	c, err := PreviewV2(v, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReviewInventoryLinksAndExistingSet(t *testing.T) {
	c := nativePending(t, orphanGame, "items: [{release: Orbit (Disc 1), file: {name: side.bin}}]\n")
	game, raw := c.OriginalDocuments()
	raw = append([]byte("# retain exact register\n"), raw...)
	c, err := Decode(c.Folder, game, raw)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := ReviewInventory(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FinishReview(inv); err == nil {
		t.Fatal("unresolved inventory accepted")
	}
	next, err := inv.WithReviewedLegacyDiscSets(map[string]*Release{"Orbit": orbitSet()})
	if err != nil {
		t.Fatal(err)
	}
	got, err := FinishReview(next)
	if err != nil {
		t.Fatal(err)
	}
	_, out := got.OriginalDocuments()
	if got.Version != 2 || got.HasDeferredDiscs() || !bytes.Equal(out, raw) || got.Game.Editions["base"].DefaultRelease != "Orbit" || got.Game.Editions["base"].Releases["earlier"].DiscSet.Discs[1].Disc != "ending" {
		t.Fatal(got.Game)
	}
	if got.Game.Extra["owner"].Content[1].Value != "keep" || got.Game.Sources["example"].Matches[0].TargetEvidence["region"].Value != "USA" || got.Game.Variants["fan"].BasedOn.Disc != "Orbit (Disc 1)" {
		t.Fatal("lost native evidence")
	}
	inv.Game.Discs["Orbit (Disc 1)"].Authority["entry_id"] = inv.Game.Extra["owner"]
	if !c.HasDeferredDiscs() || c.Game.Discs["Orbit (Disc 1)"].Authority["entry_id"].Value != "001" {
		t.Fatal("review changed original")
	}
}

func TestReviewInventoryMain(t *testing.T) {
	const body = `title: Orbit
default_release: Orbit
releases:
  Orbit: {authority: {source: redump, entry_name: Orbit}, regions: [USA], owner: {rating: 9}}
  Orbit (Bonus Disc): {}
  Extra: {}
variants:
  fan: {kind: translation, based_on: Orbit}
sources:
  local:
    matches: [{releases: [{release: Orbit, context: US}]}]
`
	c := nativePending(t, body, "items: [{release: Orbit, file: {name: first.bin}}, {release: Orbit (Bonus Disc), file: {name: second.bin}}]\n")
	inv, err := ReviewInventory(c)
	if err != nil {
		t.Fatal(err)
	}
	main, err := inv.WithReviewedLegacyMain("Orbit")
	if err != nil {
		t.Fatal(err)
	}
	set := &Release{DiscSet: &DiscSet{Discs: []Disc{{Number: 1, Disc: "Orbit"}, {Number: 2, Disc: "Orbit (Bonus Disc)", Optional: true}}}}
	next, err := main.WithReviewedLegacyDiscSets(map[string]*Release{"Orbit (set 2)": set})
	if err != nil {
		t.Fatal(err)
	}
	raw, fp := c.OriginalDocuments()
	a, b := next.OriginalDocuments()
	if !bytes.Equal(a, raw) || !bytes.Equal(b, fp) {
		t.Fatal("lost source digest")
	}
	got, err := FinishReview(next)
	if err != nil {
		t.Fatal(err)
	}
	g := got.Game
	if _, name, ok := got.Default(); !ok || name != "Orbit (set 2)" {
		t.Fatal(name)
	}
	if g.Discs["Orbit"].Extra["owner"].Content[1].Value != "9" || g.Discs["Orbit"].Extra["regions"].Content[0].Value != "USA" || !g.Editions["base"].Releases["Orbit (set 2)"].DiscSet.Discs[1].Optional {
		t.Fatal(g.Discs)
	}
	m := g.Sources["local"].Matches[0]
	if m.Targets[0].Disc != "Orbit" || m.TargetEvidence["context"].Value != "US" || got.Fingerprints.Items[0].Disc != "Orbit" || g.Variants["fan"].BasedOn.Disc != "Orbit" || c.Fingerprints.Items[0].Release != "Orbit" {
		t.Fatal("wrong owner")
	}
}

func TestReviewInventoryVolumeAddonAndCompanion(t *testing.T) {
	const key = "Music (Disc 1)"
	c := nativePending(t, `title: Music
default_release: Music (Disc 1)
releases:
  Music (Disc 1): {regions: Japan, private: [keep]}
variants:
  fan: {kind: translation, based_on: Music (Disc 1)}
sources:
  local:
    matches: [{release: Music (Disc 1), note: private}]
`, "items: [{release: Music (Disc 1), file: {name: music.bin}}]\n")
	inv, err := ReviewInventory(c)
	if err != nil {
		t.Fatal(err)
	}
	addon, err := inv.WithReviewedAddon("Game", []string{key})
	if err != nil {
		t.Fatal(err)
	}
	got, err := FinishReview(addon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 || got.Game.SchemaVersion != 3 || got.Game.AddonFor.Card != "Game" || got.Fingerprints.Items[0].Release != key || got.Game.Sources["local"].Matches[0].Targets[0].Release != key || got.Game.Variants["fan"].BasedOn.Release != key || got.Game.Editions["base"].Releases[key].Extra["private"].Content[0].Value != "keep" {
		t.Fatal(got.Game)
	}
	donor, err := inv.WithReviewedLegacyCompanion(key)
	if err != nil {
		t.Fatal(err)
	}
	side, err := FinishReview(donor)
	if err != nil {
		t.Fatal(err)
	}
	if side.HasDeferredDiscs() || len(side.Game.Editions) != 0 || side.Game.Extra["legacy_default_release"].Value != key || side.Fingerprints.Items[0].Disc != key {
		t.Fatal(side.Game)
	}
}

func TestReviewInventoryExistingDefault(t *testing.T) {
	c := nativePending(t, `title: Orbit
default_release: a
releases:
  a: {}
  b: {}
  Bonus (Disc 2): {}
disc_sets:
  Game:
    discs: [{number: 1, preferred: a}, {number: 2, preferred: b}]
`, "")
	inv, err := ReviewInventory(c)
	if err != nil {
		t.Fatal(err)
	}
	next, err := inv.WithStandaloneDiscs([]string{"Bonus (Disc 2)"})
	if err != nil {
		t.Fatal(err)
	}
	finished, err := FinishReview(next)
	if err != nil || finished.Game.Editions["base"].DefaultRelease != "Game" {
		t.Fatal(err)
	}
	next.Game.Editions["base"].DefaultRelease = "Bonus (Disc 2)"
	if _, err := FinishReview(next); err == nil {
		t.Fatal("changed default")
	}
}

func TestReviewInventoryRejectsStaleAndUnknownFields(t *testing.T) {
	c := nativePending(t, "title: Orbit\nreleases: {'Orbit (Disc 1)': {}}\n", "")
	raw, _ := c.OriginalDocuments()
	for _, s := range []string{"private: owner", "default_release: missing", "default_release: 1"} {
		changed := strings.Replace(string(raw), "source: deferred-discs-v1", "source: deferred-discs-v1\n    "+s, 1)
		card, err := Decode(c.Folder, []byte(changed), nil)
		if err != nil {
			t.Fatal(err, changed)
		}
		if _, err := ReviewInventory(card); err == nil {
			t.Fatal("accepted", s)
		}
	}
	c.Game.Title = "edited"
	if _, err := ReviewInventory(c); err == nil {
		t.Fatal("detached from review source")
	}
}
