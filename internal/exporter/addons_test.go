package exporter

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
)

const addonCard = `schema_version: 3
title: Orbit Voice Pack
addon_for: {card: Test Game}
default_edition: base
editions:
  base:
    default_release: vol-1
    releases:
      vol-1: {title: Voices I, aliases: [One voice]}
      vol-2: {title: Voices II, legacy_keys: [Old voices]}
      vol-3: {title: Voices III}
      bundle:
        disc_set:
          discs:
            - {number: 1, disc: sound}
            - {number: 2, disc: bonus, optional: true}
discs:
  sound: {aliases: ['Orbit (Disc 1)']}
  bonus: {aliases: ['Orbit (Disc 2)']}
variants:
  translated: {title: Translated voices, kind: translation, based_on: {edition: base, release: vol-2}}
`

func addonFixture(t *testing.T, packed bool) Options {
	t.Helper()
	o, _, _ := fixture(t)
	o.Platform = "psx"
	parent := addPlatform(t, o, "psx", "Orbit", []byte("main game"), "Orbit.iso")
	card := filepath.Join(filepath.Dir(parent), "Voice Pack")
	put(t, filepath.Join(card, "game.yaml"), []byte(addonCard))
	fps := "schema_version: 2\nitems:\n"
	for _, key := range []string{"vol-1", "vol-2", "vol-3", "translated", "sound", "bonus"} {
		target := "edition: base, release: " + key
		switch key {
		case "translated":
			target = "variant: " + key
		case "sound", "bonus":
			target = "disc: " + key
		}
		data := []byte("data of " + key)
		fps += fmt.Sprintf("  - {%s, file: {name: %s.iso, size: %d, sha1: '%x'}}\n", target, key, len(data), sha1.Sum(data))
	}
	fps += "  - {edition: base, release: vol-3, file: {name: 'Hint.iso'}}\n"
	hdr := syntheticCHD()
	hdr[84] = 19
	fps += fmt.Sprintf("  - {variant: translated, file: {name: converted.chd, kind: chd-combined-sha1, sha1: '%x'}}\n", hdr[84:104])
	put(t, filepath.Join(card, "fingerprints.yaml"), []byte(fps))
	put(t, filepath.Join(card, "media", "box-front.png"), []byte("bonus cover"))
	if packed {
		catalogfstest.Pack(t, filepath.Dir(parent))
	}
	return o
}

func checkAddonHold(t *testing.T, r Record) {
	t.Helper()
	if r.Status != "unsupported" || r.MatchedBy != "" || r.Game != "" || r.Release != "" || r.MetadataRelease != "" || r.Edition != "" || r.Variant != "" || len(r.Media) > 0 || len(r.Suggestions) > 0 || len(r.Playlist) > 0 || !strings.Contains(r.Reason, "add-on") || CanManuallyMatch(r) {
		t.Fatalf("add-on became playable: %+v", r)
	}
}

func TestAddonInventoryAndCachedExports(t *testing.T) {
	for _, packed := range []bool{false, true} {
		o := addonFixture(t, packed)
		put(t, filepath.Join(o.ROMRoot, "Orbit.iso"), []byte("main game"))
		for _, k := range []string{"vol-1", "vol-2", "vol-3", "translated", "sound", "bonus"} {
			put(t, filepath.Join(o.ROMRoot, "renamed-"+k+".iso"), []byte("data of "+k))
		}
		for _, name := range []string{"One voice.chd", "Old voices.iso", "Hint.iso", "Orbit Voice Pack.iso", "Orbit (Disc 01).chd"} {
			put(t, filepath.Join(o.ROMRoot, name), []byte("unknown"))
		}
		for _, dir := range []string{"mixed.m3u", "double.m3u"} {
			folder := filepath.Join(o.ROMRoot, dir)
			put(t, filepath.Join(folder, "a.iso"), []byte("main game"))
			put(t, filepath.Join(folder, "b.iso"), []byte("data of vol-3"))
			list := "a.iso\nb.iso\n"
			if dir == "double.m3u" {
				list = "b.iso\na.iso\n"
			}
			put(t, filepath.Join(folder, dir), []byte(list))
		}
		for range 2 {
			plan, err := Build(o)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Matched != 1 || plan.Unsupported != 13 {
				t.Fatalf("matched %d unsupported %d rows %+v", plan.Matched, plan.Unsupported, plan.Records)
			}
			for _, r := range plan.Records {
				if r.ROM == "Orbit.iso" {
					if r.Status != "matched" || r.Addon != nil || r.AddonFor != "" {
						t.Fatal(r)
					}
					continue
				}
				checkAddonHold(t, r)
				if r.ROM == "Orbit Voice Pack.iso" && (r.Addon == nil || r.Addon.Card != "Voice Pack" || r.AddonFor != "Test Game" || r.Addon.Release != "" || len(r.Candidates) < 3) {
					t.Fatalf("missing shared card: %+v", r)
				}
				if strings.HasPrefix(r.ROM, "renamed-") {
					if r.Addon == nil || r.Addon.Card != "Voice Pack" || r.AddonFor != "Test Game" || r.Addon.Release+r.Addon.Variant+r.Addon.Disc != strings.TrimSuffix(strings.TrimPrefix(r.ROM, "renamed-"), ".iso") {
						t.Fatal(r)
					}
				}
			}
			if list := gamelistRecords(plan); len(list.Games) != 1 || list.Games[0].Path != "./Orbit.iso" {
				t.Fatal(list)
			}
			lb, err := buildLaunchBoxProjection(plan)
			if err != nil || len(lb.Groups) != 1 || len(lb.Groups[0].Versions) != 1 {
				t.Fatal(lb, err)
			}
		}
	}
}

func TestAddonLookupRejectsSingleAndMixedGroups(t *testing.T) {
	o := addonFixture(t, false)
	hdr := syntheticCHD()
	hdr[84] = 19
	put(t, filepath.Join(o.ROMRoot, "Renamed.chd"), hdr)
	put(t, filepath.Join(o.ROMRoot, "Orbit", "X (Disc 1).chd"), syntheticCHD())
	put(t, filepath.Join(o.ROMRoot, "Orbit", "X (Disc 2).chd"), hdr)
	put(t, filepath.Join(o.ROMRoot, "Folder", "Orbit.iso"), []byte("main game"))
	put(t, filepath.Join(o.ROMRoot, "Folder", "Hint.iso"), []byte("extra"))
	catalog, err := NewLookupCatalog(o.DataRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		resolver, err := catalog.Open(systems["psx"].Platform)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && resolver.IndexStats.Cached != 2 {
			t.Fatal(resolver.IndexStats)
		}
		for _, name := range []string{"Renamed.chd", "Orbit", "Folder"} {
			var obs ObservedInput
			if name == "Folder" {
				obs, err = ObserveCatalogInput(o.ROMRoot, name)
			} else {
				obs, err = ObserveInput(o.ROMRoot, "psx", name)
			}
			if err != nil {
				t.Fatal(err)
			}
			plan, err := resolver.ResolveBindings([]ObservedInput{obs}, true)
			if err != nil {
				t.Fatal(err)
			}
			checkAddonHold(t, plan.Records[0])
		}
	}
}

func TestAddonNameCannotHideStrongGameProof(t *testing.T) {
	o := addonFixture(t, false)
	put(t, filepath.Join(o.ROMRoot, "Hint.iso"), []byte("main game"))
	plan, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	r := plan.Records[0]
	if r.Status != "matched" || r.MatchedBy != "hash" || r.Release != "Orbit" || r.Addon != nil || r.AddonFor != "" {
		t.Fatal(r)
	}
}

func TestAddonCollisionAndMissingParent(t *testing.T) {
	for _, missing := range []bool{false, true} {
		o := addonFixture(t, false)
		dir := filepath.Join(o.DataRoot, "platforms", systems["psx"].Platform, "Voice Pack")
		doc := addonCard
		if missing {
			doc = strings.Replace(doc, "card: Test Game", "card: Unavailable", 1)
		}
		put(t, filepath.Join(dir, "game.yaml"), []byte(doc))
		data := []byte("main game")
		put(t, filepath.Join(dir, "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems:\n  - {edition: base, release: vol-2, file: {name: voices.iso, size: %d, sha1: '%x'}}\n", len(data), sha1.Sum(data))))
		put(t, filepath.Join(o.ROMRoot, "Orbit.iso"), data)
		p, err := Build(o)
		if err != nil {
			t.Fatal(err)
		}
		checkAddonHold(t, p.Records[0])
	}
}

func TestAddonArcadeBindingNeverLaunches(t *testing.T) {
	o, _, _ := fixture(t)
	o.Platform = "arcade"
	path := arcadeFixture(t, o)
	put(t, filepath.Join(path, "game.yaml"), []byte("schema_version: 3\ntitle: Arcade Game\naddon_for: {card: Arcade Base}\neditions: {base: {releases: {game1: {}}}}\n"))
	putZip(t, filepath.Join(o.ROMRoot, "game1.zip"), map[string][]byte{"one.bin": []byte("test")})
	p, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	checkAddonHold(t, p.Records[0])
}

// A saved index may still contain the first edge when an ordinary base
// becomes a supplement itself. Opening the mixed index must still fail.
func TestAddonLookupRejectsCachedChain(t *testing.T) {
	o := addonFixture(t, false)
	c, err := NewLookupCatalog(o.DataRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	platform := systems["psx"].Platform
	if _, err = c.Open(platform); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(o.DataRoot, "platforms", platform, "Test Game")
	put(t, filepath.Join(path, "game.yaml"), []byte("schema_version: 3\ntitle: Another add-on\naddon_for: {card: Other}\neditions: {base: {releases: {second: {}}}}\n"))
	put(t, filepath.Join(path, "fingerprints.yaml"), []byte("schema_version: 2\nitems: []\n"))
	if _, err = c.Open(platform); err == nil || !strings.Contains(err.Error(), "addon_for") {
		t.Fatalf("chain: %v", err)
	}
}

func TestAddonPayloadLookupAndCHDRetry(t *testing.T) {
	o, _, _ := fixture(t)
	game := addPlatform(t, o, "gb", "Orbit", []byte("cart"), "Orbit.gb")
	card := filepath.Join(filepath.Dir(game), "Voice Pack")
	put(t, filepath.Join(card, "game.yaml"), []byte(addonCard))
	data := []byte("voice cart")
	put(t, filepath.Join(card, "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems:\n  - {edition: base, release: vol-3, file: {name: voices.gb, size: %d, sha1: '%x'}}\n", len(data), sha1.Sum(data))))
	put(t, filepath.Join(o.ROMRoot, "renamed.gb"), data)
	obs, err := ObserveInput(o.ROMRoot, "gb", "renamed.gb")
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewLookupCatalog(o.DataRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := c.Open(systems["gb"].Platform)
	if err != nil {
		t.Fatal(err)
	}
	for _, allow := range []bool{false, true} {
		plan, err := resolver.ResolveBindings([]ObservedInput{obs}, allow)
		if err != nil {
			t.Fatal(err)
		}
		checkAddonHold(t, plan.Records[0])
	}

	o = addonFixture(t, false)
	card = filepath.Join(o.DataRoot, "platforms", systems["psx"].Platform, "Voice Pack")
	data = syntheticCHD()
	put(t, filepath.Join(card, "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems:\n  - {edition: base, release: vol-3, file: {name: voices.chd, size: %d, sha1: '%x'}}\n", len(data), sha1.Sum(data))))
	put(t, filepath.Join(o.ROMRoot, "renamed.chd"), data)
	plan, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	r := plan.Records[0]
	checkAddonHold(t, r)
	if r.Addon == nil || r.Addon.Release != "vol-3" || r.Payload == nil || r.SHA1 == "" {
		t.Fatalf("lost CHD container proof: %+v", r)
	}
}
