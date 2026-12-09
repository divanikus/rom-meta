package romm

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogapi"
	"rommeta/internal/exporter"
)

func derivativeFixture(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "catalog")
	roms := filepath.Join(base, "roms")
	payload := []byte("synthetic translated payload")
	data := fmt.Sprintf("title: Original\ndefault_release: Original (USA)\nreleases:\n  Original (USA): {}\n  Original (Japan): {regions: [Japan]}\nvariants:\n  English:\n    kind: translation\n    title: Translated Adventure\n    based_on: Original (Japan)\n    languages: [en]\n    group: Test team\n    version: '1.0'\n  Fixed:\n    kind: fix\n    based_on: English\nsources:\n  igdb:\n    matches:\n      - {release: Original (USA), igdb_id: 10, slug: wrong-default, developer: Wrong developer}\n      - release: Original (Japan)\n        igdb_id: 20\n        slug: original-game\n        developer: Original developer\n        release_date: '1991-05-06'\n        descriptions: {en: Inherited Japanese-release prose}\n  hasheous:\n    matches:\n      - release: Original (Japan)\n        hasheous_id: 30\n        matched_query: sha1:%x\n        signatures: [NoIntros, Redump, RetroAchievements]\n", sha1.Sum(payload))
	put := func(name string, b []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	game := filepath.Join(root, "platforms", "Sega - Game Gear", "Game")
	put(filepath.Join(root, "platforms", "Sega - Game Gear", "_platform.yaml"), []byte("name: Sega - Game Gear\n"))
	put(filepath.Join(game, "game.yaml"), []byte(data))
	put(filepath.Join(game, "fingerprints.yaml"), []byte(fmt.Sprintf("items:\n  - variant: Fixed\n    source: {kind: dat, name: No-Intro}\n    file:\n      size: %d\n      sha1: %x\n", len(payload), sha1.Sum(payload))))
	put(filepath.Join(roms, "translations", "Completely renamed.gg"), payload)
	return root, roms
}

func derivativeSelection(t *testing.T, root, roms, system, platform, rom string, named bool) catalogapi.Selection {
	t.Helper()
	var observed exporter.ObservedInput
	var err error
	if named {
		observed, err = exporter.ObserveCatalogInput(roms, rom)
	} else {
		observed, err = exporter.ObserveInput(roms, system, rom)
	}
	if err != nil {
		t.Fatal(err)
	}
	server, err := catalogapi.NewLookup(catalogapi.Options{Export: exporter.Options{DataRoot: root}, LookupCacheDir: "-"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server)
	defer srv.Close()
	body, _ := json.Marshal(catalogapi.LookupRequest{Platform: platform, Inputs: []exporter.ObservedInput{observed}, GameBinding: named || system == "psx", Media: "none"})
	response, err := http.Post(srv.URL+"/v1/lookup", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	var selected catalogapi.Selection
	if err = json.NewDecoder(response.Body).Decode(&selected); err != nil {
		t.Fatal(err)
	}
	if len(selected.Inputs) != 1 {
		t.Fatalf("%+v", selected.Coverage)
	}
	return selected
}
func projectDerivative(t *testing.T, s catalogapi.Selection) (*ProviderEvidence, map[string]string) {
	t.Helper()
	item := s.Inputs[0]
	card := s.Cards[item.Record.Game]
	p := item.Payload
	ev, form, err := ProjectSnapshot(item.Record, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32, Flags: map[string]bool{"redump_match": true}}, map[string]json.RawMessage{})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Derivative == nil || ev.Derivative.Variant != "Fixed" || ev.Derivative.MetadataRelease != "Original (Japan)" || ev.Slots["igdb"].ID != 20 || ev.Slots["igdb"].Scope != "exact-release" {
		t.Fatalf("%+v", ev)
	}
	for key, value := range ev.Verification.Flags {
		if value {
			t.Fatalf("derived flag promoted: %s", key)
		}
	}
	if ev.Verification.Authority != "" || ev.Verification.HasheousMatchIndex != nil {
		t.Fatal("inherited authority")
	}
	if form["summary"] != "Inherited Japanese-release prose" || form["name"] != "Original" {
		t.Fatal(form)
	}
	if !strings.Contains(item.Record.Fields["title"].Value, "Translated Adventure") || ev.Derivative.OriginalTitle != "Original" {
		t.Fatal("lost derivative export title or original native title")
	}
	return ev, form
}
func TestVariantNativeProjectionUsesBaseAndKeepsPatchedProof(t *testing.T) {
	root, roms := derivativeFixture(t)
	selection := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
	ev, _ := projectDerivative(t, selection)
	if ev.Verification.SHA1 == "" || len(ev.Derivative.Info.Ancestors) != 1 || ev.Derivative.Info.Ancestors[0].Group != "Test team" {
		t.Fatal("lost actual proof or ancestor credit")
	}
	item := selection.Inputs[0]
	card := selection.Cards[item.Record.Game]
	proof := VerificationProof{Size: item.Payload.Size, SHA1: item.Payload.SHA1, SHA256: item.Payload.SHA256, MD5: item.Payload.MD5, CRC32: item.Payload.CRC32}
	for _, kind := range []string{"wrong base", "wrong payload", "wrong credits", "dual target", "missing variant"} {
		t.Run(kind, func(t *testing.T) {
			record := item.Record
			record.VariantInfo = nil
			raw, _ := json.Marshal(item.Record)
			if err := json.Unmarshal(raw, &record); err != nil {
				t.Fatal(err)
			}
			fp := card.Fingerprints.YAML
			p := proof
			switch kind {
			case "wrong base":
				record.MetadataRelease = "Original (USA)"
			case "wrong payload":
				p.SHA1 = strings.Repeat("f", 40)
			case "wrong credits":
				record.VariantInfo.Group = "forged"
			case "dual target":
				fp = strings.Replace(fp, "variant: Fixed", "variant: Fixed\n    release: Original (Japan)", 1)
			case "missing variant":
				record.Variant = "Absent"
			}
			if _, _, err := ProjectSnapshot(record, []byte(card.Game.YAML), []byte(fp), p, nil); err == nil {
				t.Fatal("accepted " + kind)
			}
		})
	}
}
func TestVariantNativeNameProofStaysUnverified(t *testing.T) {
	root, roms := derivativeFixture(t)
	raw, err := os.ReadFile(filepath.Join(roms, "translations", "Completely renamed.gg"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(roms, "Fixed.gg"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	s := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "Fixed.gg", true)
	ev, _ := projectDerivative(t, s)
	if ev.Derivative.MatchedBy != "catalog-name" || !emptyProof(ev.Verification) {
		t.Fatal("name proof became payload proof")
	}
}

func TestVariantNativeExplicitTitleRoundTrip(t *testing.T) {
	root, roms := derivativeFixture(t)
	game := filepath.Join(root, "platforms", "Sega - Game Gear", "Game", "game.yaml")
	raw, err := os.ReadFile(game)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("  Fixed:\n"), []byte("  Fixed:\n    title: Translated Adventure - Fixed\n"), 1)
	if err = os.WriteFile(game, raw, 0600); err != nil {
		t.Fatal(err)
	}
	selection := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
	ev, form := projectDerivative(t, selection)
	if ev.Derivative.Info.Title != "Translated Adventure - Fixed" || form["name"] != "Original" {
		t.Fatal("explicit variant title must survive verification without replacing the original native title")
	}
	item := selection.Inputs[0]
	card := selection.Cards[item.Record.Game]
	item.Record.VariantInfo.Title = "Forged variant title"
	p := item.Payload
	if _, _, err := ProjectSnapshot(item.Record, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}, nil); err == nil {
		t.Fatal("accepted a title differing from the source variant")
	}
}
func TestVariantNativeCombinedCHDStaysHeaderEvidence(t *testing.T) {
	root, roms := derivativeFixture(t)
	old := filepath.Join(root, "platforms", "Sega - Game Gear", "Game")
	game := filepath.Join(root, "platforms", "Sony - PlayStation", "Game")
	if err := os.MkdirAll(game, 0755); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(old, "game.yaml"))
	if err := os.WriteFile(filepath.Join(game, "game.yaml"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(game), "_platform.yaml"), []byte("name: Sony - PlayStation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h := make([]byte, 256)
	copy(h, "MComprHD")
	binary.BigEndian.PutUint32(h[8:12], 124)
	binary.BigEndian.PutUint32(h[12:16], 5)
	binary.BigEndian.PutUint64(h[32:40], 2352*10)
	binary.BigEndian.PutUint64(h[40:48], 124)
	binary.BigEndian.PutUint32(h[56:60], 2352*4)
	binary.BigEndian.PutUint32(h[60:64], 2352)
	h[64] = 1
	h[84] = 2
	fp := fmt.Sprintf("items:\n  - variant: Fixed\n    file:\n      kind: chd-combined-sha1\n      sha1: %s\n", hex.EncodeToString(h[84:104]))
	if err := os.WriteFile(filepath.Join(game, "fingerprints.yaml"), []byte(fp), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roms, "Translated.chd"), h, 0600); err != nil {
		t.Fatal(err)
	}
	s := derivativeSelection(t, root, roms, "psx", "Sony - PlayStation", "Translated.chd", false)
	ev, _ := projectDerivative(t, s)
	if ev.Derivative.MatchedBy != "variant-chd-header" || !emptyProof(ev.Verification) {
		t.Fatal("CHD header became raw proof")
	}
}

func TestGameOnlyVariantNativeProjectionUsesGameMetadata(t *testing.T) {
	for _, explicitDefault := range []bool{true, false} {
		t.Run(fmt.Sprint("default=", explicitDefault), func(t *testing.T) {
			root, roms := derivativeFixture(t)
			name := filepath.Join(root, "platforms", "Sega - Game Gear", "Game", "game.yaml")
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			data := strings.Replace(string(raw), "    based_on: Original (Japan)\n", "", 1)
			data = strings.Replace(data, "developer: Wrong developer}", "developer: Game developer, descriptions: {en: Game card prose}}", 1)
			if !explicitDefault {
				data = strings.Replace(data, "default_release: Original (USA)\n", "", 1)
			}
			if err = os.WriteFile(name, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			s := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
			item := s.Inputs[0]
			card := s.Cards[item.Record.Game]
			p := item.Payload
			proof := VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32, Flags: map[string]bool{"redump_match": true}}
			ev, form, err := ProjectSnapshot(item.Record, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), proof, nil)
			if err != nil {
				t.Fatal(err)
			}
			if item.Record.Release != "" || ev.Derivative.MetadataRelease != "Original (USA)" || ev.Derivative.Info.Ancestors[0].BasedOn != "" || ev.Slots["igdb"].ID != 10 || form["summary"] != "Game card prose" || form["name"] != "Original" {
				t.Fatalf("game metadata projection: %+v %v", ev, form)
			}
			for _, set := range ev.Verification.Flags {
				if set {
					t.Fatal("original verification inherited")
				}
			}
			if ev.Verification.Authority != "" || ev.Verification.HasheousMatchIndex != nil || ev.Verification.SHA1 != proof.SHA1 {
				t.Fatal("modified proof changed")
			}
			wrong := item.Record
			wrong.MetadataRelease = "Original (Japan)"
			if _, _, err := ProjectSnapshot(wrong, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), proof, nil); err == nil {
				t.Fatal("accepted arbitrary metadata release")
			}
		})
	}
}

func TestMasteringTitleProjectionByLinkScope(t *testing.T) {
	for _, linked := range []bool{false, true} {
		t.Run(fmt.Sprint("explicit_release=", linked), func(t *testing.T) {
			root, roms := derivativeFixture(t)
			name := filepath.Join(root, "platforms", "Sega - Game Gear", "Game", "game.yaml")
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			const exact = "Regional Original (The Long Night) (Japan) (6M)"
			const fallback = "Original (USA) (1M)"
			game := strings.NewReplacer("Original (Japan)", exact, "Original (USA)", fallback).Replace(string(raw))
			if !linked {
				game = strings.Replace(game, "    based_on: "+exact+"\n", "", 1)
			}
			if err := os.WriteFile(name, []byte(game), 0600); err != nil {
				t.Fatal(err)
			}
			s := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
			item := s.Inputs[0]
			card := s.Cards[item.Record.Game]
			p := item.Payload
			proof := VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}
			ev, form, err := ProjectSnapshot(item.Record, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), proof, nil)
			wantTitle, wantBase, wantRelease := "Original", "", fallback
			wantEdition := &OriginalEdition{Scope: "metadata-default"}
			if linked {
				wantTitle, wantBase, wantRelease = "Regional Original (The Long Night)", exact, exact
				wantEdition = &OriginalEdition{Scope: "declared-base", Mastering: []string{"6M"}}
			}
			if err != nil || ev.Derivative.OriginalTitle != wantTitle || form["name"] != wantTitle ||
				ev.Derivative.Info.Ancestors[0].BasedOn != wantBase || ev.Derivative.MetadataRelease != wantRelease ||
				!reflect.DeepEqual(ev.Derivative.OriginalEdition, wantEdition) ||
				item.Record.Release != "" || item.Record.ROM != "translations/Completely renamed.gg" ||
				ev.Verification.Authority != "" || ev.Verification.SHA1 != proof.SHA1 {
				t.Fatalf("unexpected projection: %+v %v %v", ev, form, err)
			}
		})
	}
}

func TestNativeVariantCHDGroupValidatesEveryMember(t *testing.T) {
	root, roms := derivativeFixture(t)
	old := filepath.Join(root, "platforms", "Sega - Game Gear", "Game")
	game := filepath.Join(root, "platforms", "Sony - PlayStation", "Game")
	if err := os.MkdirAll(game, 0755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(old, "game.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "\nsources:", "\n  Second:\n    kind: translation\n    group: Second team\nsources:", 1))
	if err = os.WriteFile(filepath.Join(game, "game.yaml"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(filepath.Dir(game), "_platform.yaml"), []byte("name: Sony - PlayStation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(roms, "translations", "Renamed")
	if err = os.MkdirAll(folder, 0755); err != nil {
		t.Fatal(err)
	}
	fps := "items:\n"
	for i := 1; i <= 2; i++ {
		h := make([]byte, 256)
		copy(h, "MComprHD")
		binary.BigEndian.PutUint32(h[8:12], 124)
		binary.BigEndian.PutUint32(h[12:16], 5)
		binary.BigEndian.PutUint64(h[32:40], 2352*10)
		binary.BigEndian.PutUint64(h[40:48], 124)
		binary.BigEndian.PutUint32(h[56:60], 2352*4)
		binary.BigEndian.PutUint32(h[60:64], 2352)
		h[64] = 1
		h[84] = byte(i)
		variant := "Fixed"
		if i == 2 {
			variant = "Second"
		}
		fps += fmt.Sprintf("  - variant: %s\n    file: {kind: chd-combined-sha1, sha1: '%x'}\n", variant, h[84:104])
		if err = os.WriteFile(filepath.Join(folder, fmt.Sprintf("Unknown (Disc %d).chd", i)), h, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(game, "fingerprints.yaml"), []byte(fps), 0600); err != nil {
		t.Fatal(err)
	}
	selected := derivativeSelection(t, root, roms, "psx", "Sony - PlayStation", "translations/Renamed", false)
	evidence, _ := projectDerivative(t, selected)
	members := evidence.Derivative.DiscVariants
	if len(members) != 2 || members[1].Variant != "Second" || members[1].MetadataRelease != "Original (USA)" ||
		!reflect.DeepEqual(members[0].OriginalEdition, &OriginalEdition{Scope: "declared-base"}) ||
		!reflect.DeepEqual(members[1].OriginalEdition, &OriginalEdition{Scope: "metadata-default"}) || !emptyProof(evidence.Verification) {
		t.Fatalf("lost independent disc evidence: %+v", evidence)
	}
	r := selected.Inputs[0].Record
	card := selected.Cards[r.Game]
	for _, kind := range []string{"missing map", "missing member", "wrong name", "wrong variant", "wrong metadata", "forged credit", "wrong header", "wrong parent", "raw proof"} {
		t.Run(kind, func(t *testing.T) {
			b, _ := json.Marshal(r)
			var changed exporter.Record
			if err := json.Unmarshal(b, &changed); err != nil {
				t.Fatal(err)
			}
			proof := VerificationProof{}
			switch kind {
			case "missing map":
				changed.DiscVariants = nil
			case "missing member":
				changed.DiscVariants = changed.DiscVariants[:1]
			case "wrong name":
				changed.DiscVariants[1].Name = "Other.chd"
			case "wrong variant":
				changed.DiscVariants[1].Variant = "Fixed"
			case "wrong metadata":
				changed.DiscVariants[1].MetadataRelease = "Original (Japan)"
			case "forged credit":
				changed.DiscVariants[1].Info.Group = "Forged"
			case "wrong header":
				h, _ := hex.DecodeString(changed.Disc.Files[1].Header)
				h[84] = 99
				changed.Disc.Files[1].Header = hex.EncodeToString(h)
			case "wrong parent":
				changed.Variant = "Second"
			case "raw proof":
				proof.SHA1 = strings.Repeat("f", 40)
			}
			if _, _, err := ProjectSnapshot(changed, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), proof, nil); err == nil {
				t.Fatal("accepted forged group")
			}
		})
	}
	t.Run("native card with independent descendants", func(t *testing.T) {
		native := `schema_version: 2
title: Original
editions:
  main:
    releases: {JP: {}, USA: {}}
variants:
  Fixed: {kind: translation, based_on: {edition: main, release: JP}}
  Second: {kind: translation, based_on: {edition: main, release: USA}}
sources:
  igdb:
    matches:
      - {targets: [{edition: main, release: JP}], igdb_id: 20}
`
		if err := os.WriteFile(filepath.Join(game, "game.yaml"), []byte(native), 0600); err != nil {
			t.Fatal(err)
		}
		s := derivativeSelection(t, root, roms, "psx", "Sony - PlayStation", "translations/Renamed", false)
		r := s.Inputs[0].Record
		c := s.Cards[r.Game]
		project := func() (*ProviderEvidence, error) {
			ev, _, err := ProjectSnapshot(r, []byte(c.Game.YAML), []byte(c.Fingerprints.YAML), VerificationProof{}, nil)
			return ev, err
		}
		ev, err := project()
		if err != nil || ev.Derivative == nil || len(ev.Derivative.DiscVariants) != 2 || ev.Derivative.DiscVariants[0].MetadataRelease != "JP" || ev.Derivative.DiscVariants[1].MetadataRelease != "USA" {
			t.Fatal(err, ev)
		}
		r.DiscVariants[1].Variant = "Fixed"
		if _, err := project(); err == nil {
			t.Fatal("second disc accepted first variant's proof")
		}
	})
}

func TestVariantNativeDisplayUsesOriginalAndPreservesOwnerName(t *testing.T) {
	root, roms := derivativeFixture(t)
	selection := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
	item := selection.Inputs[0]
	card := selection.Cards[item.Record.Game]
	proof := VerificationProof{Size: item.Payload.Size, SHA1: item.Payload.SHA1, SHA256: item.Payload.SHA256, MD5: item.Payload.MD5, CRC32: item.Payload.CRC32}
	for _, tc := range []struct {
		name, current, want string
		locked              bool
	}{
		{"blank", "", "Original", false},
		{"filesystem", "Completely renamed", "Original", false},
		{"previous variant title", item.Record.Fields["title"].Value, "Original", false},
		{"custom name", "My custom title", "My custom title", false},
		{"locked", "Completely renamed", "Completely renamed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := map[string]json.RawMessage{"name": raw(tc.current), "fs_name_no_tags": raw("Completely renamed")}
			if tc.locked {
				before["locked_fields"] = raw([]string{"name"})
			}
			_, form, err := ProjectSnapshot(item.Record, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), proof, before)
			if err != nil {
				t.Fatal(err)
			}
			if form["name"] != tc.want {
				t.Fatalf("name %q; want %q", form["name"], tc.want)
			}
		})
	}
}

func TestNonTranslationVariantKeepsItsOwnNativeTitle(t *testing.T) {
	root, roms := derivativeFixture(t)
	file := filepath.Join(root, "platforms", "Sega - Game Gear", "Game", "game.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, bytes.ReplaceAll(data, []byte("kind: translation"), []byte("kind: hack")), 0600); err != nil {
		t.Fatal(err)
	}
	s := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
	item := s.Inputs[0]
	card := s.Cards[item.Record.Game]
	p := item.Payload
	ev, form, err := ProjectSnapshot(item.Record, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(form["name"], "Translated Adventure") || ev.Derivative.OriginalTitle != "" {
		t.Fatal(form, ev.Derivative)
	}
}
