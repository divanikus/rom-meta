package catalogmodel

import (
	"bytes"
	"strings"
	"testing"

	"rommeta/internal/catalogyaml"
)

func TestPortableFilenameEvidence(t *testing.T) {
	const name = "Орбита (日本) [v1.0].bin"
	c := validationFixture()
	c.Game.Variants["fix"].DiscSet = variantSet()
	game, _, err := EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	// Equal names and even equal sizes do not establish shared bytes.
	owners := []string{"edition: main, release: us", "variant: hack", "disc: game", "disc: fix"}
	for _, size := range []string{"", ", size: 4096"} {
		fp := "items:\n"
		for _, owner := range owners {
			fp += "  - {" + owner + ", file: {name: '" + name + "'" + size + "}}\n"
		}
		card, err := Decode(c.Folder, game, []byte(fp))
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate([]*Card{card}); err != nil {
			t.Fatal(err)
		}
		g, f, err := EncodeV2(card)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Decode(c.Folder, g, f)
		if err != nil {
			t.Fatal(err)
		}
		items := again.Fingerprints.Items
		if !bytes.Equal(game, g) || len(items) != len(owners) ||
			items[0].Edition != "main" || items[0].Release != "us" || items[1].Variant != "hack" ||
			items[2].Disc != "game" || items[3].Disc != "fix" {
			t.Fatalf("changed owners: %s\n%s", g, f)
		}
		for _, item := range items {
			file := item.Extra["file"]
			if !item.FilenameHint() || item.ID != "" || catalogyaml.Scalar(catalogyaml.Value(&file, "name")) != name ||
				(catalogyaml.Value(&file, "size") != nil) != (size != "") ||
				catalogyaml.Value(&file, "sha1") != nil || catalogyaml.Value(&file, "sha256") != nil {
				t.Fatalf("changed filename evidence: %s", f)
			}
		}
	}
}

func TestPortableVariantKeySurvivesHash(t *testing.T) {
	const game = `schema_version: 2
title: Orbit
editions: {}
variants:
  Orbit [English v1.0]:
    kind: translation
`
	const key = "Orbit [English v1.0]"
	const prefix = "items: [{variant: '" + key + "', file: {name: Orbit.sfc"
	card, err := Decode("Orbit", []byte(game), []byte(prefix+"}}]"))
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := EncodeV2(card)
	if err != nil {
		t.Fatal(err)
	}
	withHash, err := Decode("Orbit", g, []byte(prefix+", size: 32, sha1: "+strings.Repeat("a", 40)+"}}]"))
	if err != nil {
		t.Fatal(err)
	}
	updated, _, err := EncodeV2(withHash)
	if err != nil || !bytes.Equal(g, updated) || withHash.Game.Variants[key] == nil ||
		withHash.Fingerprints.Items[0].Variant != key || withHash.Fingerprints.Items[0].FilenameHint() {
		t.Fatalf("key changed after adding output evidence: %v\n%s", err, updated)
	}
}

func TestPortableFilenameRejectsBadEvidence(t *testing.T) {
	for _, owner := range []string{"edition: plus, release: usa", "variant: fan", "disc: opening"} {
		for _, field := range []string{
			"name: ''", "name: '   '", "name: null", "name: 123", "name: [demo]",
			"name: .", "name: ..", "name: C:demo.bin", "name: ../demo.bin", "name: 'sub\\demo.bin'", "name: /demo.bin",
			"name: demo.bin, sha1: null", "name: demo.bin, md5: bad", "name: demo.bin, crc32: bad",
			"name: demo.bin, size: 0", "name: demo.bin, size: -1", "name: demo.bin, size: '128'",
		} {
			fp := "items: [{" + owner + ", file: {" + field + "}}]"
			if _, err := Decode("Orbit", []byte(portableGame), []byte(fp)); err == nil {
				t.Errorf("accepted %s", fp)
			}
		}
	}
	for _, field := range []string{
		"size: 32, sha1: bad", "size: 32, sha256: null", "size: 32, sha1: ''",
		"sha1: " + strings.Repeat("a", 40), "size: 32, crc32: abcdefab",
		"kind: chd-combined-sha1", "kind: chd-combined-sha1, sha1: '" + strings.Repeat("0", 40) + "'",
	} {
		fp := "items: [{variant: fan, file: {name: demo.chd, " + field + "}}]"
		if _, err := Decode("Orbit", []byte(portableGame), []byte(fp)); err == nil {
			t.Errorf("filename masked invalid evidence: %s", fp)
		}
	}
}

func TestLegacyVariantFilenameStillRequiresHash(t *testing.T) {
	const game = "title: Orbit\nreleases: {us: {}}\nvariants: {fan: {kind: translation}}\n"
	const fp = "items: [{variant: fan, file: {name: Orbit.bin}}]"
	if _, err := Decode("Orbit", []byte(game), []byte(fp)); err == nil || !strings.Contains(err.Error(), "strong payload hash") {
		t.Fatalf("unexpected v1 result: %v", err)
	}
}
