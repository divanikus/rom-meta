package discreview

import (
	"fmt"
	"slices"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestExactLaterPositionHints(t *testing.T) {
	a := &Proposal{Platform: "Console", Folder: "Game", Groups: []Group{{Name: "Orbit (Europe)", Members: []Member{{Key: "Orbit (Europe) (Disc 1)", Position: 1}, {Key: "Orbit (Europe) (Disc 2)", Position: 2}}}}}
	b := &Proposal{Platform: "Console", Folder: "Extras", Remaining: []string{"Orbit (Europe) (Disc 3) (Clips)", "Orbit (USA) (Disc 3) (Clips)", "Orbit (Europe) (Disc 3) (Clips) (Limited Edition)", "Orbit (Europe) (Disk 3) (Clips)"}}
	correlateExtensions([]*Proposal{a, b})
	if len(b.Extensions) != 1 || b.Extensions[0].Folder != "Game" || b.Extensions[0].Key != b.Remaining[0] {
		t.Fatal(b.Extensions)
	}
}

func inventoryGame(key string) string {
	return fmt.Sprintf(`schema_version: 2
title: Orbit
editions: {}
discs:
  %q:
    hold: disc fragment without an accepted set
    regions: [USA]
    authority: {source: redump, entry_name: %q}
migration_review:
  source: deferred-discs-v1
  reasons:
    - 'entry "%s": disc fragment without an accepted set'
`, key, key, key)
}

func TestInventoryPublishedCompanionAndFolder(t *testing.T) {
	root := t.TempDir()
	const local = "Orbit (USA) (Disc 2) (Strategy)"
	const remote = "Orbit (USA) (Disc 1) (Codes)"
	putCard(t, root, "Second", "Orbit", inventoryGame(local), "")
	putCard(t, root, "First", "Orbit", "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {'"+remote+"': {}}}}\n", "")
	putCard(t, root, "Other", "Orbit", "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {unrelated: {}}}}\n", "")
	solo, err := Plan(root, []string{"Second"}, "", nil)
	if err != nil || len(solo.Cards) != 1 || len(solo.Cards[0].Inventory) != 0 {
		t.Fatal(solo, err)
	}
	all, err := Plan(root, []string{"Second", "Other", "First"}, "", nil)
	if err != nil || len(all.Cards) != 1 {
		t.Fatal(all, err)
	}
	r := all.Cards[0]
	if r.Status != solo.Cards[0].Status || len(r.Related) != 0 || len(r.Groups) != 0 {
		t.Fatal("inventory hints changed a decision", r)
	}
	expected := []InventoryHint{
		{Kind: "same_folder", Platform: "Other", Folder: "Orbit"},
		{Kind: "possible_companion", Fragment: local, Platform: "First", Folder: "Orbit", Edition: "base", Release: remote, Key: remote},
	}
	if !slices.Equal(r.Inventory, expected) {
		t.Fatalf("%+v", r.Inventory)
	}
}

func TestInventoryCompanionBoundaries(t *testing.T) {
	for _, tc := range []struct {
		source string
		peers  []string
		want   string
	}{
		{"(Disc 1) (Unl)", []string{"(Disc 2) (Strategy) (Unl)"}, "possible_companion"},
		{"(Disc 1)", []string{"(Disc 2) (Rev 1)"}, "same_folder"},
		{"(Disc 1)", []string{"(Disc 2)", "(Disc 2) (Rev 1)"}, "same_folder"},
		{"(Disc 1 of 3)", []string{"(Disc 2 of 3)"}, "same_folder"},
		{"(Disc 1)", []string{"(Disk 2)"}, "same_folder"},
		{"(Disc 1)", []string{"(Disc 1)"}, "same_folder"},
		{"(Disc 1)", []string{"(Disc 2) (Beta)"}, "same_folder"},
	} {
		releases := map[string]*cm.Release{}
		for _, s := range tc.peers {
			releases["Orbit (EU) "+s] = &cm.Release{}
		}
		idx := newInventoryIndex()
		idx.add("P", []*cm.Card{{Folder: "Orbit", Game: cm.Game{Editions: map[string]*cm.Edition{"base": {Releases: releases}}}}})
		r := &Proposal{Platform: "Q", Folder: "Orbit", Fragments: []Member{DescribeKey("Orbit (EU) " + tc.source)}}
		idx.annotate([]*Proposal{r})
		if len(r.Inventory) != 1 || r.Inventory[0].Kind != tc.want {
			t.Errorf("%+v: %+v", tc, r.Inventory)
		}
	}
}

func TestInventoryLocalOwnersAndPositions(t *testing.T) {
	const base = "Orbit (USA)"
	const disc = "Orbit (USA) (Disc 1) (1M)"
	const alt = "Orbit (USA) (Disc 1) (2M)"
	owner := &cm.Card{Folder: "Parent", Game: cm.Game{Editions: map[string]*cm.Edition{
		"main": {Releases: map[string]*cm.Release{
			base: {DiscSet: &cm.DiscSet{Discs: []cm.Disc{
				{Number: 1, Disc: disc, Alternatives: []string{alt}},
				{Number: 2, Disc: "Orbit (USA) (Disc 2)", Card: "Elsewhere"},
			}}},
			"Orbit (Japan)":                {},
			"Orbit (USA) (Beta)":           {},
			"Orbit (USA) (Disc 1) (Rev A)": {},
		}},
	}}}
	for _, tc := range []struct {
		key, kind string
		count     int
	}{
		{"Orbit (USA) (Bonus Disc)", "possible_owner", 1},
		{"Orbit DLC (USA) (Install Disc)", "possible_base_edition", 1},
		{"Orbit - Ultimate Edition (USA) (Disc 2)", "possible_base_edition", 1},
		{"Orbit (USA) (Disc 1) (3M)", "same_position", 2},
		{"Orbit (USA) (Disc 2)", "other_position", 2},
		{"Orbit (USA) (Disc 2) (Rev B)", "", 0},
		{"Orbit (Europe) (Disc 2)", "", 0},
		{"Orbit 2 (USA) (Disc 2)", "", 0},
		{"Orbit (USA) (Disc 2) (Unknown)", "", 0},
	} {
		c := evidenceCard(t, "Extra", inventoryGame(tc.key), "")
		idx := newInventoryIndex()
		idx.add("P", []*cm.Card{owner, c})
		row := &Proposal{Platform: "P", Folder: c.Folder, Fragments: []Member{DescribeKey(tc.key)}}
		idx.annotate([]*Proposal{row})
		count := 0
		for _, h := range row.Inventory {
			if h.Kind == tc.kind {
				count++
			}
			if h.Fragment != tc.key || h.Folder != "Parent" || h.Release != base || h.Edition != "main" || (h.Key != "" && h.Key != disc && h.Key != alt) {
				t.Fatalf("%s: %+v", tc.key, h)
			}
		}
		if count != tc.count || (tc.count == 0 && len(row.Inventory) > 0) {
			t.Fatalf("%s: %+v", tc.key, row.Inventory)
		}
		got := slices.Clone(row.Inventory)
		idx.annotate([]*Proposal{row})
		if !slices.Equal(got, row.Inventory) {
			t.Fatal("unstable hints")
		}
	}
}

func TestInventoryLanguageHintsOnlyWhenOneListIsAbsent(t *testing.T) {
	const base = "Orbit (Germany)"
	for _, tc := range []struct {
		source, target string
		want, check    bool
	}{
		{"", " (En,De)", true, true},
		{" (En,De)", "", true, true},
		{" (En,De)", " (En,De)", true, false},
		{" (En,De)", " (Fr,De)", false, false},
		{" (Special)", "", false, false},
	} {
		k := "Orbit - Legendary Edition (Germany)" + tc.source + " (Disc 2)"
		name := base + tc.target
		c := evidenceCard(t, "Extra", inventoryGame(k), "")
		target := &cm.Card{Folder: "Parent", Game: cm.Game{Editions: map[string]*cm.Edition{
			"base": {Releases: map[string]*cm.Release{name: {}}},
		}}}
		idx := newInventoryIndex()
		idx.add("P", []*cm.Card{c, target})
		r := &Proposal{Platform: "P", Folder: c.Folder, Fragments: []Member{DescribeKey(k)}}
		idx.annotate([]*Proposal{r})
		if !tc.want && len(r.Inventory) != 0 || tc.want && (len(r.Inventory) != 1 || r.Inventory[0].CheckLanguages != tc.check || r.Inventory[0].Kind != "possible_base_edition" || r.Inventory[0].Release != name) {
			t.Errorf("%+v: %+v", tc, r.Inventory)
		}
	}
}
