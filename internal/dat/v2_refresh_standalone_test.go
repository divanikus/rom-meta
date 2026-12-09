package dat

import (
	"bytes"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

const volumeKeyForRefresh = "Course (Europe) (Disc 2) (Volume B)"

func refreshRedump(t *testing.T, rows ...datGame) *cm.Card {
	t.Helper()
	cards, _, err := buildV2(Plan{Authority: "redump", PlatformName: "Philips - CD-i", InputPath: "snapshot.dat"}, bundleV2Games(rows), ImportOptions{})
	if err != nil || len(cards) != 1 {
		t.Fatalf("expected one Redump card, got %d: %v", len(cards), err)
	}
	if err := cm.Validate(cards); err != nil {
		t.Fatal(err)
	}
	return cards[0]
}

func reviewedVolume(t *testing.T, row datGame) *cm.Card {
	t.Helper()
	c := refreshRedump(t, row)
	key := row.Name
	r := v2Release(key)
	r.Title = "Curated volume"
	r.Authority = c.Game.Discs[key].Authority
	r.LegacyKeys = []string{key}
	delete(c.Game.Discs, key)
	c.Game.DefaultEdition = "base"
	c.Game.Editions["base"] = &cm.Edition{DefaultRelease: key, Releases: map[string]*cm.Release{key: r}}
	for i := range c.Fingerprints.Items {
		f := &c.Fingerprints.Items[i]
		f.Edition, f.Release, f.Disc = "base", key, ""
	}
	if err := markStandalone(c, key); err != nil {
		t.Fatal(err)
	}
	if err := cm.Validate([]*cm.Card{c}); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestV2RefreshReviewedStandalone(t *testing.T) {
	const key = volumeKeyForRefresh
	old := reviewedVolume(t, refreshGame(key, "12", "a"))
	next := refreshGame(key, "34", "a")
	next.Serial = "CD-2"
	next.ROMs[0].Name = "new track.bin"
	run := func(c *cm.Card) ([]byte, []byte) {
		cards, moves := refreshed(t, []*cm.Card{c}, []*cm.Card{refreshRedump(t, next)})
		if len(cards) != 1 || len(moves) != 0 || len(c.Game.Discs) != 0 || len(c.Fingerprints.Items) != 1 {
			t.Fatalf("unexpected changes: %v, %v", cards, moves)
		}
		ed := c.Game.Editions["base"]
		r := ed.Releases[key]
		f := c.Fingerprints.Items[0]
		if ed.DefaultRelease != key || !isReviewedStandalone(r, key) || r.Title != "Curated volume" ||
			r.Authority["entry_id"].Value != "34" || r.Authority["serial"].Value != "CD-2" ||
			f.Release != key || f.Edition != "base" || f.Disc != "" || v2Field(f.Extra, "file", "name") != "new track.bin" ||
			v2Field(f.Extra, "source", "entry_id") != "34" {
			t.Fatal("lost reviewed release or stale DAT evidence", r, f)
		}
		g, p, err := cm.EncodeV2(c)
		if err != nil {
			t.Fatal(err)
		}
		return g, p
	}
	g, p := run(old)
	reread, err := cm.Decode(old.Folder, g, p)
	if err != nil {
		t.Fatal(err)
	}
	g2, p2 := run(reread)
	if !bytes.Equal(g, g2) || !bytes.Equal(p, p2) {
		t.Fatal("repeated refresh changed the reviewed volume")
	}
}

func TestV2RefreshStandaloneConflicts(t *testing.T) {
	const key = volumeKeyForRefresh
	for _, test := range []string{"no review", "missing legacy key", "no authority name", "renamed", "no inference", "manual hold", "different hashes", "filename only", "partial hashes", "new set", "new incomplete set", "other authority", "reverse"} {
		t.Run(test, func(t *testing.T) {
			row := refreshGame(key, "12", "a")
			switch test {
			case "filename only":
				row.ROMs[0].SHA1 = ""
			case "partial hashes":
				row.ROMs = append(row.ROMs, datROM{Name: "other.bin", Size: "12"})
			}
			old := reviewedVolume(t, row)
			r := old.Game.Editions["base"].Releases[key]
			fresh := refreshRedump(t, row)
			switch test {
			case "no review":
				delete(r.Extra, "standalone_review")
			case "missing legacy key":
				r.LegacyKeys = nil
			case "no authority name":
				delete(r.Authority, "entry_name")
			case "renamed":
				fresh = refreshRedump(t, refreshGame("Course (Europe) (Disc 2) (Volume C)", "12", "a"))
			case "no inference":
				delete(fresh.Game.Discs[key].Extra, "inference")
			case "manual hold":
				fresh.Game.Discs[key].Hold = "manual"
			case "different hashes":
				fresh = refreshRedump(t, refreshGame(key, "12", "b"))
			case "new set":
				fresh = refreshRedump(t, row, refreshGame("Course (Europe) (Disc 1) (Volume B)", "13", "b"))
			case "new incomplete set":
				fresh = refreshRedump(t, row, refreshGame("Course (Europe) (Disc 3) (Volume B)", "13", "b"))
			case "other authority":
				other := v2Fields(map[string]string{"source": "no-intro"})["source"]
				r.Authority["source"], fresh.Game.Discs[key].Authority["source"] = other, other
			case "reverse":
				old, fresh = fresh, old
			}
			cards, moves, conflicts, err := refreshV2([]*cm.Card{old}, []*cm.Card{fresh})
			if err != nil || len(conflicts) == 0 || cards != nil || moves != nil {
				t.Fatalf("expected review conflict: %v, %v", conflicts, err)
			}
		})
	}
}
