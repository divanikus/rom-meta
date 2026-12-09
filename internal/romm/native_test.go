package romm

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeEditionAPISnapshot(t *testing.T) {
	for _, variant := range []bool{false, true} {
		root, roms := derivativeFixture(t)
		dir := filepath.Join(root, "platforms", "Sega - Game Gear", "Game")
		data := []byte("synthetic translated payload")
		game := `schema_version: 2
title: Common
editions:
  old: {releases: {usa: {}}}
  plus: {title: Original, releases: {usa: {title: Original}}}
variants:
  Fixed: {title: Patched, kind: translation, languages: [en], based_on: {edition: plus, release: usa}}
sources:
  igdb:
    matches:
      - {targets: [{edition: old, release: usa}], igdb_id: 10, developer: Wrong}
      - {targets: [{edition: plus, release: usa}], igdb_id: 20, developer: Right}
`
		target := "edition: plus\n   release: usa"
		if variant {
			target = "variant: Fixed"
		}
		fps := fmt.Sprintf("schema_version: 2\nitems:\n - %s\n   source: {kind: dat, name: No-Intro}\n   file: {name: synthetic.gg, size: %d, sha1: \"%x\"}\n - edition: old\n   release: usa\n   file: {name: synthetic.gg}\n", target, len(data), sha1.Sum(data))
		for name, s := range map[string]string{"game.yaml": game, "fingerprints.yaml": fps} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
		item := s.Inputs[0]
		r := item.Record
		if r.Edition != "plus" || r.MetadataRelease != "usa" {
			t.Fatal(r)
		}
		c := s.Cards[r.Game]
		p := item.Payload
		proof := VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}
		before := map[string]json.RawMessage{"name": json.RawMessage(`"Owner title"`), "locked_fields": json.RawMessage(`["name"]`)}
		ev, form, err := ProjectSnapshot(r, []byte(c.Game.YAML), []byte(c.Fingerprints.YAML), proof, before)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Slots["igdb"].ID != 20 || (ev.Derivative != nil) != variant || ev.Verification.Flags["nointro_match"] == variant || form["name"] != "Owner title" {
			t.Fatalf("evidence: %+v, form: %v", ev, form)
		}
		r.Edition = "old"
		if _, _, err = ProjectSnapshot(r, []byte(game), []byte(fps), proof, nil); err == nil {
			t.Fatal("cross-edition proof accepted")
		}
	}
}
