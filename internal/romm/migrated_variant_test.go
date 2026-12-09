package romm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestMigratedVariantDisplayDoesNotGrantProviderIdentity(t *testing.T) {
	root, roms := derivativeFixture(t)
	dir := filepath.Join(root, "platforms", "Sega - Game Gear", "Game")
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	raw := strings.Replace(string(read("game.yaml")), "    based_on: Original (Japan)\n", "", 1)
	raw = strings.Replace(raw, "developer: Wrong developer}", "developer: Game developer, descriptions: {en: Game card prose}}", 1)
	fp := strings.Replace(string(read("fingerprints.yaml")), "    file:\n", "    file:\n      name: Game.gg\n", 1)
	old, err := cm.Decode(filepath.Base(dir), []byte(raw), []byte(fp))
	if err != nil {
		t.Fatal(err)
	}
	c, err := cm.PreviewV2(old, nil)
	if err != nil {
		t.Fatal(err)
	}
	game, files, err := cm.EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	const donor = "Original (USA)"
	if err := os.MkdirAll(filepath.Join(dir, "media", donor), 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"game.yaml": game, "fingerprints.yaml": files, filepath.Join("media", donor, "box-front.world.local.png"): []byte("synthetic cover")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
	item := s.Inputs[0]
	r := item.Record
	if r.Variant != "Fixed" || r.Edition != "" || r.Release != "" || r.MetadataRelease != "" || r.Fields["description"].FromRelease != donor || r.Media["cover"].FromRelease != donor {
		t.Fatalf("unexpected display selection: %+v", r)
	}
	card := s.Cards[r.Game]
	p := item.Payload
	proof := VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}
	ev, form, err := ProjectSnapshot(r, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), proof, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Derivative == nil || ev.Derivative.OriginalEdition != nil || ev.Derivative.MetadataRelease != "" || ev.Slots["igdb"].ID != 0 || form["summary"] != "Game card prose" || form["igdb_id"] != "" {
		t.Fatalf("borrowed display became provider evidence: %+v %v", ev, form)
	}
	r.MetadataRelease = donor
	if _, _, err := ProjectSnapshot(r, game, files, proof, nil); err == nil {
		t.Fatal("display donor accepted as a binding")
	}
}
