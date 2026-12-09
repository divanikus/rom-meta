package dat

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

func TestV2BuildDATMatchesLegacyProjection(t *testing.T) {
	plan := Plan{Authority: "no-intro", PlatformName: "Example", MemberPath: "dir/intro.dat"}
	games := []datGame{
		{ID: "0008", Name: "Orbit (USA)", CloneOf: "0007", Serial: "0010", Version: "1.0", ROMs: []datROM{{Name: "Orbit.sfc", Size: "2048", SHA1: strings.Repeat("a", 40), CRC32: "00001234", MD5: strings.Repeat("b", 32), SHA256: strings.Repeat("c", 64), Status: "verified", Serial: "0004"}}},
		{ID: "0007", Name: "Orbit (Japan)", ROMs: []datROM{{Name: "Original.sfc"}}},
	}
	opts := ImportOptions{PlatformRegionPriority: map[string][]string{"Example": {"japan", "usa"}}}
	bundles := bundleV2Games(games)
	if len(bundles) != 1 {
		t.Fatal(bundles)
	}
	cards, report, err := buildV2(plan, bundles, opts)
	if err != nil || len(cards) != 1 || report.Added != 0 {
		t.Fatal(cards, report, err)
	}
	c := cards[0]
	a, b, err := catalogmodel.EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(a, []byte("entries:")) || bytes.Contains(a, []byte("discs:")) || bytes.Contains(b, []byte("  - id:")) {
		t.Fatal(string(a), string(b))
	}
	f, err := renderFingerprintsYAML(plan, bundles[0])
	if err != nil {
		t.Fatal(err)
	}
	old, err := catalogmodel.Decode(c.Folder, []byte(renderGameYAML(plan, bundles[0], opts)), []byte(f))
	if err != nil {
		t.Fatal(err)
	}
	// Compare payload semantics rather than optional v1 IDs or YAML styles.
	if e, r, ok := c.Default(); !ok || e != "base" || r != "Orbit (Japan)" || old.Game.Editions[e].DefaultRelease != r {
		t.Fatal(e, r, ok)
	}
	if len(c.Fingerprints.Items) != 2 || len(old.Fingerprints.Items) != 2 {
		t.Fatal(string(b))
	}
	for i, fp := range c.Fingerprints.Items {
		legacy := old.Fingerprints.Items[i]
		if fp.Release != legacy.Release || fp.Edition != legacy.Edition || fp.Variant != "" || fp.Disc != "" {
			t.Fatal(fp)
		}
		for _, k := range []string{"file", "dump", "source"} {
			one, two := fp.Extra[k], legacy.Extra[k]
			var left, right map[string]string
			if one.Decode(&left) != nil || two.Decode(&right) != nil || !reflect.DeepEqual(left, right) {
				t.Fatal(k, left, right, string(b))
			}
		}
	}
	again, err := catalogmodel.Decode(c.Folder, a, b)
	if err != nil {
		t.Fatal(err)
	}
	r := again.Game.Editions["base"].Releases["Orbit (USA)"]
	for key, want := range map[string]string{"entry_id": "0008", "serial": "0010", "cloneof_id": "0007", "version": "1.0", "source": "no-intro"} {
		if got := r.Authority[key]; got.Value != want || got.Tag != "!!str" {
			t.Fatal(key, got)
		}
	}
	if !again.Fingerprints.Items[0].FilenameHint() {
		t.Fatal("lost filename hint")
	}
	slices.Reverse(games)
	other, _, err := buildV2(plan, bundleV2Games(games), opts)
	if err != nil {
		t.Fatal(err)
	}
	x, y, err := catalogmodel.EncodeV2(other[0])
	if err != nil || !bytes.Equal(a, x) || !bytes.Equal(b, y) {
		t.Fatal("input order changed catalog", err)
	}
}

func TestV2BuildDiscMetadataAndComponents(t *testing.T) {
	games := []datGame{
		{Name: "Orbit VII (Europe) (Disc 00) (Opening Disc)", ID: "0009", Version: "1.2", ROMs: []datROM{{Name: "orbit.cue"}, {Name: "orbit (Track 1).bin"}, {Name: "orbit (Track 2).bin"}}},
		{Name: "Orbit VII (Europe) (Disc 01) (Game Disc)", ID: "0010", Version: "1.2", ROMs: []datROM{{Name: "play.chd"}}},
		{Name: "Orbit VII (Europe) (Disc 0) (Beta) (1999-01-12)", ID: "0011", ROMs: []datROM{{Name: "beta.iso"}}},
	}
	cards, report, err := buildV2(Plan{Authority: "redump", PlatformName: "Example", LayoutHint: "optical", Version: "revision"}, bundleV2Games(games), ImportOptions{})
	if err != nil || len(cards) != 1 || report.Added != 1 || report.Held != 1 {
		t.Fatal(cards, report, err)
	}
	c := cards[0]
	game, fp, err := catalogmodel.EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	c, err = catalogmodel.Decode(c.Folder, game, fp)
	if err != nil {
		t.Fatal(err)
	}
	if c.Folder != "Orbit VII" || len(c.Game.Discs) != 3 || len(c.Fingerprints.Items) != 5 || len(c.Game.Editions["base"].Releases) != 1 {
		t.Fatal(string(game), string(fp))
	}
	set := c.Game.Editions["base"].Releases["Orbit VII (Europe)"].DiscSet
	if set.Boot != nil || len(set.Discs) != 2 || set.Discs[0].Role != "opening" || set.Discs[0].Number != 0 || set.Discs[0].Label != "00" || set.Discs[1].Role != "game" || set.Discs[1].Label != "01" {
		t.Fatal(set)
	}
	meta := set.Extra["inference"]
	if catalogyaml.Scalar(catalogyaml.Value(&meta, "rule")) != discRuleV2 || catalogyaml.Scalar(catalogyaml.Value(&meta, "source_revision")) != "revision" {
		t.Fatal(meta)
	}
	if c.Game.Discs[games[2].Name].Hold == "" {
		t.Fatal("unresolved beta became playable")
	}
	refs := map[string]int{}
	for _, f := range c.Fingerprints.Items {
		if f.Release != "" || f.Edition != "" || f.Disc == "" {
			t.Fatal(f)
		}
		refs[f.Disc]++
	}
	if refs[games[0].Name] != 3 || refs[games[1].Name] != 1 || refs[games[2].Name] != 1 {
		t.Fatal(refs)
	}
}

func TestV2DiscPathsUseSameNumberingAsDAT(t *testing.T) {
	for name, labels := range map[string][]string{
		"Roman":  {"Disk I of II", "Disk II of II"},
		"Padded": {"CD 00 of 02", "CD 01 of 02"},
		"Letter": {"Disc A", "Disc B", "Disc C", "Disc D", "Disc E", "Disc F", "Disc G", "Disc H", "Disc I"},
		"Lower":  {"CD i of 2", "CD ii of 2"},
	} {
		t.Run(name, func(t *testing.T) {
			var paths []string
			var games []datGame
			for _, label := range labels {
				title := "Test VII (Japan) (" + label + ")"
				games = append(games, datGame{Name: title})
				paths = append(paths, "dir\\"+title+".cue", "dir\\"+title+" (Track 1).bin")
			}
			slices.Reverse(paths)
			observed := InferV2DiscPaths(paths)
			if observed.Added != 1 || observed.Skipped != len(labels) {
				t.Fatal(observed)
			}
			cards, report, err := buildV2(Plan{Authority: "redump"}, bundleV2Games(games), ImportOptions{})
			if err != nil || len(cards) != 1 || report.Added != 1 {
				t.Fatal(err, report)
			}
			set := cards[0].Game.Editions["base"].Releases["Test VII (Japan)"].DiscSet
			for i, label := range labels {
				n := i + 1
				if name == "Padded" {
					n = i
				}
				member := observed.Entries[0].Members[i]
				if member.Slot != n || set.Discs[i].Number != n || set.Discs[i].Label != strings.Fields(label)[1] || !strings.HasSuffix(member.Release, games[i].Name+".cue") {
					t.Fatal(label, set, member)
				}
			}
		})
	}
}

func TestV2DiscReviewBoundaries(t *testing.T) {
	for _, suffixes := range [][]string{
		{"(Disc I)"}, {"(Disc X)", "(Disc II)"}, {"(Disc 1)", "(Disc III)"}, {"(Disc 1)", "(Disc 3)"}, {"(Disc 1 of 3)", "(Disc 2 of 3)"},
		{"(Disc 1 of 2)", "(Disc 2 of 3)"}, {"(Disc 01)", "(Disc 1)", "(Disc 2)"}, {"(Disc 1) (Rev A)", "(Disc 2) (Rev B)"},
		{"(Disc 1) (Demo)", "(Disc 2) (Demo)"}, {"(Disc 1) (Bonus Disc)", "(Disc 2) (Bonus Disc)"},
		{"(Disc 1) (Track 1)", "(Disc 2) (Track 1)"}, {"(Disc 1) (Red)", "(Disc 2) (Blue)"}, {"(Play Disc)", "(Install Disc)"}, {"(Disc 1) (Disc 2)", "(Disc 2)"},
	} {
		var games []datGame
		for _, suffix := range suffixes {
			games = append(games, datGame{Name: "Orbit " + suffix})
		}
		cards, r, err := buildV2(Plan{Authority: "redump"}, bundleV2Games(games), ImportOptions{})
		if err != nil || r.Held == 0 || r.Added != 0 {
			t.Fatal(suffixes, r, err)
		}
		for _, c := range cards {
			if len(c.Game.Editions) != 0 {
				t.Fatal(suffixes, c)
			}
			if _, _, err := catalogmodel.EncodeV2(c); err != nil {
				t.Fatal(err)
			}
		}
	}
	games := []datGame{{Name: "Different (Disc 1)", Version: "1"}, {Name: "Different (Disc 2)", Version: "2"}}
	_, r, err := buildV2(Plan{Authority: "redump"}, bundleV2Games(games), ImportOptions{})
	if err != nil || r.Held != 1 || r.Added != 0 {
		t.Fatal(r, err)
	}
	paths := []string{"X/Orbit (Disc 1).chd", "Y/Orbit (Disc 2).chd", "X/Orbit (Track 1).bin", "X/Orbit VII.chd", "X/Orbit (Disc 2).m3u", "X/Orbit (Disc 1) (Track 1).iso"}
	if got := InferV2DiscPaths(paths); got.Held != 2 || got.Skipped != 4 || got.Added != 0 {
		t.Fatal(got)
	}
}

func TestV2BuildRejectsUnsupportedInputs(t *testing.T) {
	for i, rows := range [][]datGame{
		{{Name: "Orbit"}, {Name: "Orbit"}},
		{{Name: "Orbit", IsMachine: true}}, {{Name: "Orbit", Disks: []datROM{{Name: "track"}}}},
		{{Name: "Orbit", ROMs: []datROM{{Name: "data", Size: "-1"}}}},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if _, _, err := buildV2(Plan{}, bundleV2Games(rows), ImportOptions{}); err == nil {
				t.Fatal("accepted bad input")
			}
		})
	}
}
