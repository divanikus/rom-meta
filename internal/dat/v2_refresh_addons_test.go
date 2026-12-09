package dat

import (
	"fmt"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func addonRows() []datGame {
	var rows []datGame
	for i, title := range []string{"Amber", "Beryl", "Coral"} {
		rows = append(rows, refreshGame(fmt.Sprintf("Voices (Japan) (Disc %d) (%s)", i+1, title), fmt.Sprint(i+1), []string{"a", "b", "c"}[i]))
	}
	return rows
}

func addonInput(t *testing.T, rows ...datGame) *cm.Card {
	t.Helper()
	cards, _, err := buildV2(Plan{Authority: "redump", PlatformName: "Sony - PlayStation", InputPath: "snapshot.dat"}, []gameBundle{{Folder: "Voices", Title: "Voices", Releases: rows}}, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return cards[0]
}

func addonVolumes(t *testing.T, rows []datGame) *cm.Card {
	t.Helper()
	c := addonInput(t, rows...)
	c.Game.SchemaVersion = 3
	c.Game.AddonFor = &cm.AddonFor{Card: "Orbit"}
	c.Game.DefaultEdition = "base"
	ed := &cm.Edition{DefaultRelease: "vol-1", Releases: map[string]*cm.Release{}}
	c.Game.Editions = map[string]*cm.Edition{"base": ed}
	for i, row := range rows {
		key := fmt.Sprintf("vol-%d", i+1)
		rec := c.Game.Discs[row.Name]
		if rec == nil || rec.Hold == "" {
			t.Fatalf("expected inferred fragment %s, got %+v", row.Name, rec)
		}
		ed.Releases[key] = &cm.Release{Title: key, Authority: rec.Authority, LegacyKeys: []string{row.Name}}
		delete(c.Game.Discs, row.Name)
		for j := range c.Fingerprints.Items {
			f := &c.Fingerprints.Items[j]
			if f.Disc == row.Name {
				f.Release, f.Edition, f.Disc = key, "base", ""
			}
		}
	}
	if err := cm.Validate([]*cm.Card{c}); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestV2RefreshAddonVolumes(t *testing.T) {
	for _, test := range []string{"same", "new issue", "disappeared", "changed", "renamed", "manual hold", "split", "weak", "different name same hash", "real set"} {
		t.Run(test, func(t *testing.T) {
			rows := addonRows()
			if test == "weak" {
				rows[0].ROMs[0].SHA1 = ""
			}
			old := addonVolumes(t, rows)
			rows = addonRows()
			rows[0].ID = "44"
			rows[0].Serial = "A-04"
			switch test {
			case "new issue":
				rows = append(rows, refreshGame("Voices (Japan) (Disc 4) (Diamond)", "4", "d"))
			case "disappeared":
				rows = rows[:2]
			case "changed":
				rows[1].ROMs[0].SHA1 = rows[2].ROMs[0].SHA1
			case "renamed":
				rows[1].Name = "Voices (Japan) (Disc 2) (Unverified)"
			case "weak":
				rows[0].ROMs[0].SHA1 = ""
			case "different name same hash":
				rows[0].Name, rows[1].Name = rows[1].Name, rows[0].Name
			}
			fresh := addonInput(t, rows...)
			incoming := []*cm.Card{fresh}
			switch test {
			case "manual hold":
				fresh.Game.Discs[rows[0].Name].Hold = "manual"
			case "split", "new issue":
				var err error
				incoming, _, err = buildV2(Plan{Authority: "redump", PlatformName: "Sony - PlayStation", InputPath: "snapshot.dat"}, bundleV2Games(rows), ImportOptions{})
				if err != nil || len(incoming) != len(rows) {
					t.Fatal(err, incoming)
				}
			case "real set":
				set := &cm.DiscSet{}
				for i, row := range rows {
					set.Discs = append(set.Discs, cm.Disc{Number: i + 1, Disc: row.Name})
					fresh.Game.Discs[row.Name].Hold = ""
				}
				fresh.Game.Editions = map[string]*cm.Edition{"base": {Releases: map[string]*cm.Release{"box": {DiscSet: set}}}}
			}
			cards, moves, conflicts, err := refreshV2([]*cm.Card{old}, incoming)
			if err != nil {
				t.Fatal(err)
			}
			if test != "same" && test != "split" {
				if len(conflicts) == 0 || len(cards) > 0 || len(moves) > 0 {
					t.Fatal("expected review", conflicts, cards, moves)
				}
				return
			}
			if len(cards) != 1 || len(moves) > 0 || len(conflicts) > 0 {
				t.Fatal(cards, moves, conflicts)
			}
			got := cards[0]
			ed := got.Game.Editions["base"]
			if got.Game.AddonFor.Card != "Orbit" || len(ed.Releases) != 3 || len(got.Game.Discs) != 0 || ed.DefaultRelease != "vol-1" || ed.Releases["vol-1"].Authority["serial"].Value != "A-04" {
				t.Fatal(got.Game)
			}
			for _, f := range got.Fingerprints.Items {
				if f.Edition != "base" || f.Disc != "" || ed.Releases[f.Release] == nil {
					t.Fatalf("lost direct release: %+v", f)
				}
			}
		})
	}
}
