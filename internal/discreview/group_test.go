package discreview

import (
	"reflect"
	"slices"
	"testing"
)

func TestGroupKeysScopeAndPositions(t *testing.T) {
	keys := []string{"Orbit (Japan) (Disc 2) (Play)", "Orbit (Japan) (Disc 1) (Install)",
		"Orbit (Japan) (Disc 2) (Play) (Rev 1)", "Orbit (Japan) (Disc 1) (Install) (Rev 1)",
		"Orbit (USA) (Disc 2) (Game Disc)", "Orbit (USA) (Disc 1) (Installation Disc)",
		"Orbit (Japan) (Disc 2) (Play) (Rev A)", "Orbit (USA) (Bonus Disc)"}
	original := slices.Clone(keys)
	groups, left := GroupKeys(keys)
	if !slices.Equal(keys, original) || len(groups) != 3 || !slices.Equal(left, keys[6:]) {
		t.Fatalf("groups=%+v left=%v keys=%v", groups, left, keys)
	}
	for i, g := range groups {
		a, b := g.Members[0], g.Members[1]
		if g.Kind != "roles" || len(g.Members) != 2 || a.Position != 1 || b.Position != 2 || a.Role != "install" || b.Role != "play" || a.Key != keys[i*2+1] || b.Key != keys[i*2] {
			t.Fatalf("group=%+v", g)
		}
	}
	slices.Reverse(keys)
	again, rest := GroupKeys(keys)
	if !reflect.DeepEqual(groups, again) || !slices.Equal(rest, left) {
		t.Fatal("non-deterministic grouping")
	}
}

func TestGroupKeysNumbering(t *testing.T) {
	for _, tc := range []struct {
		a, b  string
		start int
	}{
		{"(Disc 01 of 2)", "(Disc 02 of 2)", 1},
		{"[CD A]", "[CD B]", 1},
		{"(Disk I)", "(Disk II)", 1},
		{"(Disc 0)", "(Disc 1)", 0},
	} {
		groups, left := GroupKeys([]string{"Set " + tc.b, "Set " + tc.a})
		if len(left) != 0 || len(groups) != 1 || groups[0].Kind != "exact" || groups[0].Members[0].Position != tc.start || groups[0].Members[1].Position != tc.start+1 {
			t.Errorf("%+v => %+v %v", tc, groups, left)
		}
	}
}

func TestGroupKeysRejectConflicts(t *testing.T) {
	for _, keys := range [][]string{
		{"Set (Disc 1)", "Set (Disc 3)"}, {"Set (Disc 1)", "Set (Disk 2)"},
		{"Set (Disc 1)", "Set (Disc 01)", "Set (Disc 2)"},
		{"Set (Disc 1 of 3)", "Set (Disc 2 of 3)"},
		{"Set (Disc 1 of 2)", "Set (Disc 2)"},
		{"Set (Disc 1) (Track 1)", "Set (Disc 2) (Track 1)"},
		{"Set (USA) (Disc 1)", "Set (USA) (En) (Disc 2)"},
		{"Set (Disc 1) (Japan)", "Set (Disc 2) (USA)"},
		{"Set (Disc 1) (En)", "Set (Disc 2) (De)"},
		{"Set (Disc 1) (Multiplayer Edition)", "Set (Disc 2) (Campaign)"},
		{"Set (Disc 1) (Campaign Build 2024)", "Set (Disc 2) (Campaign Build 2025)"},
		{"Set (Disc 1) (Campaign) (Standard)", "Set (Disc 2) (Multiplayer) (Deluxe)"},
		{"Set (Japan) (Disc 1) (Standard)", "Set (Japan) (Disc 2) (Deluxe)", "Set (USA) (Disc 1) (Standard)", "Set (USA) (Disc 2) (Deluxe)"},
		{"Set (Disc 1) (Build 1)", "Set (Disc 2) (Build 2)"},
		{"Set (Disc 1) (Rev A)", "Set (Disc 2) (Rev B)"},
		{"Set (Disc 1) (Beta) (2000-02-01)", "Set (Disc 2) (Beta) (2000-02-02)"},
		{"Set (Disc 1) (Unl)", "Set (Disc 2) (Rev 1)"},
		{"Set (Disc 1) (Opaque)", "Set (Disc 2) (Other)"},
		{"Set (Disc 1) (1M)", "Set (Disc 2) (2M)"},
		{"Set (Disc 1) (Disc 2)", "Set (Disc 1)"},
		{"Set (Disc 1) in title", "Set (Disc 2) in title"},
		{"Set (Disc 1) (Install Disc) (Game Disc)", "Set (Disc 2)"},
		{"Set (Play Disc)", "Set (Install Disc)"},
		{"Set (Disc 1) (Volume 2)", "Set (Disc 2) (Volume 1)"},
	} {
		groups, left := GroupKeys(keys)
		slices.Sort(keys)
		if len(groups) > 0 || !slices.Equal(left, keys) {
			t.Errorf("%v => %+v %v", keys, groups, left)
		}
	}
}

func TestGroupKeysSubtitleEvidence(t *testing.T) {
	for _, keys := range [][]string{
		{"Space + Ocean (Disc 1) (Space)", "Space + Ocean (Disc 2) (Ocean)"},
		{"Set (Disc 1) (Campaign)", "Set (Disc 2) (Multiplayer)"},
		{"Set (Disc 1) (Volume 1)", "Set (Disc 2) (Volume 2)"},
		{"Set (Japan) (Disc 1) (Luna)", "Set (USA) (Disc 1) (Luna)", "Set (Japan) (Disc 2) (Vega)", "Set (USA) (Disc 2) (Vega)"},
	} {
		groups, left := GroupKeys(keys)
		if len(groups)*2 != len(keys) || len(left) > 0 {
			t.Errorf("%v => %+v %v", keys, groups, left)
		}
		for _, g := range groups {
			if g.Kind != "roles" || g.Members[1].Subtitle == "" {
				t.Errorf("group=%+v", g)
			}
		}
	}
}

func TestDescribeKey(t *testing.T) {
	for _, tc := range []struct {
		key, role string
		position  int
	}{
		{"Set (Disc 0) (Opening Disc)", "opening", 0},
		{"Set (Bonus Disc)", "bonus", -1},
		{"Set (Movie Disc)", "movie", -1},
		{"Set (Disc 2) (Trailer Disc)", "trailer", 2},
		{"Set (Disc 2) (Install Disc)", "install", 2},
		{"Set (CD 1) (Game Disc)", "play", 1},
		{"Set (Play Disk)", "play", -1},
		{"Set 2024 (Disc II)", "", -1},
		{"Bonus Disc Club (USA)", "", -1},
	} {
		m := DescribeKey(tc.key)
		if m.Key != tc.key || m.Role != tc.role || m.Position != tc.position {
			t.Errorf("%+v => %+v", tc, m)
		}
	}
}
