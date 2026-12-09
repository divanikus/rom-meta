package romm

import (
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNativeAPIVariantAncestry(t *testing.T) {
	for _, test := range []struct{ name, base, edition, release string }{
		{"collision", ", based_on: {edition: main, release: Fan}", "main", "Fan"},
		{"game only", "", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, roms := derivativeFixture(t)
			dir := filepath.Join(root, "platforms", "Sega - Game Gear", "Game")
			game := fmt.Sprintf(`schema_version: 2
title: Common
default_edition: main
editions:
  main:
    default_release: other
    releases: {Fan: {}, Fixed: {}, other: {}}
variants:
  Fan: {kind: translation, title: Localized, languages: [en]%s}
  Fixed: {kind: fix, based_on: {variant: Fan}}
sources:
  igdb:
    matches:
      - {igdb_id: 20, developer: Right}
`, test.base)
			data := []byte("synthetic translated payload")
			fps := fmt.Sprintf("schema_version: 2\nitems:\n  - variant: Fixed\n    file: {name: patched.gg, size: %d, sha1: '%x'}\n", len(data), sha1.Sum(data))
			for name, s := range map[string]string{"game.yaml": game, "fingerprints.yaml": fps} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
					t.Fatal(err)
				}
			}
			selection := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
			item := selection.Inputs[0]
			r := item.Record
			if r.Edition != test.edition || r.MetadataRelease != test.release || r.Variant != "Fixed" || r.Release != "" || r.VariantInfo == nil || !slices.Equal(r.VariantInfo.Chain, []string{"Fixed", "Fan"}) {
				t.Fatal(r)
			}
			c := selection.Cards[r.Game]
			p := item.Payload
			proof := VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}
			ev, _, err := ProjectSnapshot(r, []byte(c.Game.YAML), []byte(c.Fingerprints.YAML), proof, nil)
			if err != nil || ev.Derivative == nil || ev.Derivative.MetadataRelease != test.release || len(ev.Derivative.Info.Ancestors) != 1 {
				t.Fatal(err, ev)
			}
			r.VariantInfo.Chain = []string{"Fixed"}
			if _, _, err := ProjectSnapshot(r, []byte(c.Game.YAML), []byte(c.Fingerprints.YAML), proof, nil); err == nil {
				t.Fatal("truncated ancestry accepted")
			}
		})
	}
}
