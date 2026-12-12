package dat

import (
	"bytes"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

func refreshGame(name, id, digest string) datGame {
	rom := datROM{Name: name + ".bin", Size: "4096"}
	if digest != "" {
		rom.SHA1 = strings.Repeat(digest, 40)
	}
	return datGame{Name: name, ID: id, ROMs: []datROM{rom}}
}
func refreshInput(t *testing.T, folder string, rows ...datGame) *cm.Card {
	t.Helper()
	cards, _, err := buildV2(Plan{Authority: "no-intro", PlatformName: "Console", InputPath: "snapshot.dat"}, []gameBundle{{Folder: folder, Title: folder, Releases: rows}}, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := cm.Validate(cards); err != nil {
		t.Fatal(err)
	}
	return cards[0]
}
func refreshed(t *testing.T, before, after []*cm.Card) ([]*cm.Card, []v2MediaMove) {
	t.Helper()
	cards, moves, conflicts, err := refreshV2(before, after)
	if len(conflicts) > 0 || err != nil {
		t.Fatal(conflicts, err)
	}
	return cards, moves
}

func TestV2RefreshAfterFoldSharesDirectDisc(t *testing.T) {
	old := refreshInput(t, "Quest", refreshGame("Quest", "1", "a"))
	// Fold kept the standalone release's DAT authority and moved its
	// identical files to the disc shared with the boxed edition.
	r := old.Game.Editions["base"].Releases["Quest"]
	r.DiscSet = &cm.DiscSet{Discs: []cm.Disc{{Number: 1, Disc: "Quest"}}}
	old.Game.Discs = map[string]*cm.Entry{"Quest": {}, "Setup": {}}
	old.Game.Editions["boxed"] = &cm.Edition{Releases: map[string]*cm.Release{
		"Quest": {DiscSet: &cm.DiscSet{Discs: []cm.Disc{{Number: 1, Disc: "Quest"}, {Number: 2, Disc: "Setup"}}}},
	}}
	f := &old.Fingerprints.Items[0]
	f.Disc, f.Release, f.Edition = "Quest", "", ""
	before := []*cm.Card{old}
	if err := cm.Validate(before); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		cards, moves := refreshed(t, before, []*cm.Card{refreshInput(t, "Quest", refreshGame("Quest", "2", "a"))})
		if len(cards) != 1 || len(moves) != 0 || len(old.Fingerprints.Items) != 1 || f.Disc != "Quest" ||
			r.Authority["entry_id"].Value != "2" || v2Field(f.Extra, "source", "entry_id") != "2" {
			t.Fatal("lost the shared file or its DAT authority")
		}
	}
	changed := refreshInput(t, "Quest", refreshGame("Quest", "2", "b"))
	if _, _, conflicts, err := refreshV2(before, []*cm.Card{changed}); err != nil || len(conflicts) == 0 {
		t.Fatal("changed disc was not held for review", conflicts, err)
	}
}

func TestV2RefreshSwapPreservesReviewedOwners(t *testing.T) {
	const a = "Quest (USA) (Beta 6)"
	const b = "Quest (USA) (Beta 7)"
	old := refreshInput(t, "Curated", refreshGame(a, "z007", "a"), refreshGame(b, "z008", "b"))
	ed := old.Game.Editions["base"]
	old.Game.Editions = map[string]*cm.Edition{"special": ed}
	old.Game.DefaultEdition = "special"
	ed.DefaultRelease = a
	ed.Releases[a].LegacyKeys = []string{a}
	ed.Releases[b].LegacyKeys = []string{b}
	for i := range old.Fingerprints.Items {
		old.Fingerprints.Items[i].Edition = "special"
	}
	ed.Releases[a].Title = "Handpicked"
	old.Game.Variants = map[string]*cm.Variant{"Fan": {Kind: "translation", BasedOn: &cm.Base{Edition: "special", Release: a}}}
	old.Game.Sources = map[string]cm.Source{"provider": {Matches: []cm.Match{{
		Targets:        []cm.Target{{Edition: "special", Release: b}},
		TargetEvidence: cm.Extras{"notes": *catalogyaml.StringSequence([]string{"regional"})},
	}}}}
	old.Fingerprints.Items[0].ID = "manual-1"
	file := old.Fingerprints.Items[0].Extra["file"]
	if err := catalogyaml.Set(&file, "private", catalogyaml.StringSequence([]string{"x"})); err != nil {
		t.Fatal(err)
	}
	old.Fingerprints.Items[0].Extra["file"] = file
	input := func() []*cm.Card {
		return []*cm.Card{refreshInput(t, "Quest", refreshGame(a, "z008", "b"), refreshGame(b, "z007", "a"), refreshGame("Quest (Japan)", "z009", "c"))}
	}
	cards, moves := refreshed(t, []*cm.Card{old}, input())
	if len(cards) != 1 || cards[0].Folder != "Curated" || len(moves) != 2 || ed.DefaultRelease != b ||
		ed.Releases[b].Title != "Handpicked" || ed.Releases[b].Authority["entry_id"].Value != "z007" ||
		ed.Releases["Quest (Japan)"] == nil || old.Game.Variants["Fan"].BasedOn.Release != b ||
		old.Game.Sources["provider"].Matches[0].Targets[0].Release != a {
		t.Fatalf("lost ownership %+v / %+v", ed, moves)
	}
	f := old.Fingerprints.Items[0]
	file = f.Extra["file"]
	if f.Release != b || f.Edition != "special" || f.ID != "manual-1" || v2Field(f.Extra, "file", "name") != b+".bin" || catalogyaml.Value(&file, "private") == nil {
		t.Fatal("lost fingerprint evidence", f)
	}
	g, p, err := cm.EncodeV2(old)
	if err != nil {
		t.Fatal(err)
	}
	reread, err := cm.Decode(old.Folder, g, p)
	if err != nil {
		t.Fatal(err)
	}
	match := reread.Game.Sources["provider"].Matches[0]
	notes := match.TargetEvidence["notes"]
	if match.Targets[0].Release != a || strings.Join(catalogyaml.Strings(&notes), "") != "regional" {
		t.Fatal("lost provider evidence during rename", match)
	}
	again, moves := refreshed(t, []*cm.Card{reread}, input())
	g2, p2, err := cm.EncodeV2(again[0])
	if err != nil || len(moves) != 0 || !bytes.Equal(g, g2) || !bytes.Equal(p, p2) {
		t.Fatalf("repeat changed %v %v\n%s\n%s", moves, err, g2, p2)
	}
}

func TestV2RefreshMergedEditionsWithAndWithoutReview(t *testing.T) {
	mk := refreshGame("Mortal Kombat 3 (USA)", "A", "a")
	ultimate := refreshGame("Ultimate Mortal Kombat 3 (USA)", "B", "b")
	extra := refreshGame("Ultimate Mortal Kombat 3 (Europe)", "C", "c")
	input := func(review, added bool) []*cm.Card {
		rows := []datGame{ultimate}
		if added {
			rows = append(rows, extra)
		}
		cards := []*cm.Card{refreshInput(t, "MK3", mk), refreshInput(t, "UMK3", rows...)}
		if !review {
			return cards
		}
		cards, err := placeV2Editions(cards, []v2EditionInput{{From: "UMK3", Game: "MK3", Edition: "ultimate", Title: "Ultimate"}}, Plan{}, ImportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return cards
	}
	cards, _ := refreshed(t, nil, input(true, false))
	g, p, err := cm.EncodeV2(cards[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, review := range []bool{true, false} {
		old, err := cm.Decode("MK3", g, p)
		if err != nil {
			t.Fatal(err)
		}
		cards, moves := refreshed(t, []*cm.Card{old}, input(review, false))
		g2, p2, err := cm.EncodeV2(cards[0])
		if err != nil || len(cards) != 1 || len(moves) > 0 || !bytes.Equal(g, g2) || !bytes.Equal(p, p2) {
			t.Fatalf("repeat (review %t): %v, moves %v\n%s\n%s", review, err, moves, g2, p2)
		}
		cards, _ = refreshed(t, cards, input(review, true))
		if len(cards) != 1 || cards[0].Game.Editions["ultimate"].Releases[extra.Name] == nil || cards[0].Game.Editions["base"].Releases[extra.Name] != nil {
			t.Fatalf("new release assigned to wrong edition (review %t)", review)
		}
	}
}

func TestV2RefreshExplicitPlacementMustAgree(t *testing.T) {
	for _, discs := range []bool{false, true} {
		rows := []datGame{refreshGame("Remake", "A", "a")}
		if discs {
			rows = []datGame{refreshGame("Remake (Disc 1)", "A", "a"), refreshGame("Remake (Disc 2)", "B", "b")}
		}
		original := func() []*cm.Card {
			return []*cm.Card{refreshInput(t, "Original", refreshGame("Original", "C", "c")), refreshInput(t, "Remake", rows...)}
		}
		review := v2EditionInput{From: "Remake", Game: "Original", Edition: "special"}
		placed := func(key string) []*cm.Card {
			r := review
			r.Edition = key
			cards, err := placeV2Editions(original(), []v2EditionInput{r}, Plan{}, ImportOptions{})
			if err != nil {
				t.Fatal(err)
			}
			return cards
		}
		for _, before := range [][]*cm.Card{original(), placed("previous")} {
			cards, moves, conflicts, err := refreshV2(before, placed("special"), review)
			if err != nil || len(cards)+len(moves) != 0 || !strings.Contains(strings.Join(conflicts, " "), "requested placement") {
				t.Fatalf("silently ignored review, discs %t: %v, %v", discs, conflicts, err)
			}
		}
		before := placed("special")
		before[0].Folder = "Renamed by owner"
		before[0].Game.LegacyKeys = []string{"Original"}
		cards, moves, conflicts, err := refreshV2(before, placed("special"), review)
		if err != nil || len(cards) != 1 || len(moves)+len(conflicts) != 0 || cards[0].Folder != "Renamed by owner" {
			t.Fatalf("ignored game alias, discs %t: %v, %v", discs, conflicts, err)
		}
	}
}

func TestV2RefreshMergedDiscEdition(t *testing.T) {
	one := refreshGame("Quest (Disc 1)", "A", "a")
	two := refreshGame("Quest (Disc 2)", "B", "b")
	base := refreshGame("Quest original", "C", "c")
	extra := refreshGame("Quest (Europe)", "D", "d")
	original, err := placeV2Editions([]*cm.Card{refreshInput(t, "Original", base), refreshInput(t, "Quest", one, two)}, []v2EditionInput{{From: "Quest", Game: "Original", Edition: "remake"}}, Plan{}, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := refreshed(t, original, []*cm.Card{refreshInput(t, "Original", base), refreshInput(t, "Quest", one, two, extra)})
	if len(again) != 1 || again[0].Game.Editions["remake"].Releases[extra.Name] == nil {
		t.Fatal("disc-only edition lost the assignment of the original bundle")
	}
}

func TestV2RefreshRetainsUnambiguousLegacyKey(t *testing.T) {
	before := refreshInput(t, "Game", refreshGame("Old", "1", "a"))
	before.Game.Editions["base"].Releases["Old"].LegacyKeys = []string{"Old"}
	after := refreshInput(t, "Game", refreshGame("New", "1", "a"))
	cards, _ := refreshed(t, []*cm.Card{before}, []*cm.Card{after})
	if target, ok := cards[0].Game.ResolveTarget("Old"); !ok || target.Release != "New" {
		t.Fatal("lost legacy key", target)
	}
}

func TestV2RefreshOwnerKeyAndAdditionalEvidence(t *testing.T) {
	before := refreshInput(t, "Game", refreshGame("Old", "1", "a"))
	ed := before.Game.Editions["base"]
	ed.Releases["Owner key"] = ed.Releases["Old"]
	delete(ed.Releases, "Old")
	ed.DefaultRelease = "Owner key"
	before.Fingerprints.Items[0].Release = "Owner key"
	file := before.Fingerprints.Items[0].Extra["file"]
	if err := file.Encode(map[string]string{"name": "alternate.bin"}); err != nil {
		t.Fatal(err)
	}
	before.Fingerprints.Items = append(before.Fingerprints.Items, cm.Fingerprint{Edition: "base", Release: "Owner key", Extra: cm.Extras{"file": file}})
	after := refreshInput(t, "Game", refreshGame("New", "1", "a"))
	cards, moves := refreshed(t, []*cm.Card{before}, []*cm.Card{after})
	items := cards[0].Fingerprints.Items
	if len(moves) > 0 || ed.Releases["Owner key"].Authority["entry_name"].Value != "New" || len(items) != 2 || v2Field(items[1].Extra, "file", "name") != "alternate.bin" {
		t.Fatal("owner key or evidence changed")
	}
}

func TestV2RefreshSourceAndInventory(t *testing.T) {
	for _, tc := range []struct {
		name     string
		old, new []datGame
		problem  string
	}{
		{"no IDs", []datGame{refreshGame("A", "", "a")}, []datGame{refreshGame("B", "", "a")}, ""},
		{"renumbered", []datGame{refreshGame("A", "001", "a")}, []datGame{refreshGame("B", "002", "a")}, ""},
		{"changed bytes", []datGame{refreshGame("A", "001", "a")}, []datGame{refreshGame("A", "001", "b")}, "file inventory"},
		{"moved ID", []datGame{refreshGame("A", "001", "a"), refreshGame("B", "002", "b")}, []datGame{refreshGame("A", "001", "b"), refreshGame("B", "002", "a")}, "conflicting"},
		{"missing", []datGame{refreshGame("A", "1", "a"), refreshGame("B", "2", "b")}, []datGame{refreshGame("A", "1", "a")}, "disappeared"},
		{"duplicate ID", nil, []datGame{refreshGame("A", "1", "a"), refreshGame("B", "1", "b")}, "duplicate ID"},
		{"hint enriched", []datGame{refreshGame("A", "1", "")}, []datGame{refreshGame("A", "1", "a")}, ""},
		{"ambiguous signature", []datGame{refreshGame("A", "1", "a"), refreshGame("B", "2", "a")}, []datGame{refreshGame("C", "", "a")}, "multiple owners"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before []*cm.Card
			if len(tc.old) > 0 {
				before = []*cm.Card{refreshInput(t, "Title", tc.old...)}
			}
			after := refreshInput(t, "Title", tc.new...)
			cards, _, conflicts, err := refreshV2(before, []*cm.Card{after})
			if err != nil {
				t.Fatal(err)
			}
			if tc.problem != "" {
				if !strings.Contains(strings.Join(conflicts, " "), tc.problem) || len(cards) > 0 {
					t.Fatal(conflicts)
				}
				return
			}
			if len(conflicts) > 0 || len(cards) != 1 {
				t.Fatal(conflicts)
			}
			r := cards[0].Game.Editions["base"].Releases[tc.new[0].Name]
			if r == nil || r.Authority["entry_id"].Value != tc.new[0].ID || cards[0].Fingerprints.Items[0].FilenameHint() {
				t.Fatal("missing refreshed identity")
			}
		})
	}
}

func TestV2RefreshWholeInventory(t *testing.T) {
	game := refreshGame("A", "1", "a")
	game.ROMs = append(game.ROMs, refreshGame("second", "", "b").ROMs[0])
	a := refreshInput(t, "Title", game)
	game.ROMs[0], game.ROMs[1] = game.ROMs[1], game.ROMs[0]
	b := refreshInput(t, "Title", game)
	refreshed(t, []*cm.Card{a}, []*cm.Card{b})
	game.ROMs[1].SHA1 = strings.Repeat("c", 40)
	_, _, conflicts, err := refreshV2([]*cm.Card{a}, []*cm.Card{refreshInput(t, "Title", game)})
	if err != nil || len(conflicts) == 0 {
		t.Fatal("shared file matched entire release", err)
	}
}

func TestV2RefreshHeldAndCompanionDiscs(t *testing.T) {
	first := refreshGame("Quest (Disc 1)", "A", "a")
	second := refreshGame("Quest (Disc 2)", "B", "b")
	held := refreshInput(t, "Quest", first)
	if held.Game.Discs[first.Name].Hold == "" {
		t.Fatal("unheld fragment")
	}
	cards, _ := refreshed(t, []*cm.Card{held}, []*cm.Card{refreshInput(t, "Quest", first, second)})
	if cards[0].Game.Discs[first.Name].Hold != "" || len(cards[0].Game.Editions["base"].Releases) != 1 {
		t.Fatal("completed set missing")
	}
	// Split the reviewed set over two owners and add a variant using the second disc.
	c := cards[0]
	peer := refreshInput(t, "Bonus", second)
	peer.Game.Discs[second.Name].Hold = ""
	delete(c.Game.Discs, second.Name)
	c.Fingerprints.Items = c.Fingerprints.Items[:1]
	set := c.Game.Editions["base"].Releases["Quest"].DiscSet
	set.Discs[1].Card = peer.Folder
	set.Discs[1].Label = "II"
	set.Discs[1].Optional = true
	peer.Game.Variants = map[string]*cm.Variant{"mod": {Kind: "hack", BasedOn: &cm.Base{Disc: second.Name}}}
	second.Name = "Quest (Disc 02)"
	second.ROMs[0].Name = "changed.bin"
	cards, moves := refreshed(t, []*cm.Card{c, peer}, []*cm.Card{refreshInput(t, "Quest", first, second)})
	if len(cards) != 2 || len(moves) != 1 || moves[0].Folder != "Bonus" || set.Discs[1].Disc != second.Name ||
		set.Discs[1].Label != "II" || !set.Discs[1].Optional || peer.Game.Variants["mod"].BasedOn.Disc != second.Name ||
		peer.Fingerprints.Items[0].Disc != second.Name {
		t.Fatal(moves, set.Discs)
	}
}
