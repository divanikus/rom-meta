package dat

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

func TestV2RefreshReviewedAlternatives(t *testing.T) {
	const name = "Orbit (USA)"
	first := refreshGame(name+" (Disc 1)", "1", "a")
	second := refreshGame(name+" (Disc 2)", "2", "b")
	alt := refreshGame(first.Name+" (Alt)", "3", "c")
	game := "title: Orbit\ndefault_release: " + first.Name + "\nreleases:\n"
	fp := "items:\n"
	for _, g := range []datGame{first, second, alt} {
		game += fmt.Sprintf("  %[1]q: {title: Orbit, regions: [USA], authority: {source: redump, entry_name: %[1]q, entry_id: %[2]q, serial: XYZ}}\n", g.Name, g.ID)
		fp += fmt.Sprintf("  - {release: %q, file: {name: %q, size: 4096, sha1: %q}}\n", g.Name, g.ROMs[0].Name, g.ROMs[0].SHA1)
	}
	game += fmt.Sprintf(`disc_sets:
  %q:
    boot: 2
    discs:
      - {number: 1, preferred: %q}
      - {number: 2, preferred: %q}
`, name, first.Name, second.Name)
	old, err := cm.Decode("Orbit", []byte(game), []byte(fp))
	if err != nil {
		t.Fatal(err)
	}
	resolved, _, err := resolveDiscReview(old, discReview{AddAlternatives: []reviewAlternative{{Set: name, Number: 1, Disc: alt.Name}}})
	if err != nil {
		t.Fatal(err)
	}
	native, err := cm.PreviewV2(resolved, nil)
	if err != nil {
		t.Fatal(err)
	}
	declaration, err := yaml.Marshal(native.Game.Editions["base"].Releases[name].DiscSet)
	if err != nil {
		t.Fatal(err)
	}
	// Redump still infers an orphan. Refresh the authority ID without
	// replacing the reviewed set, restoring a hold or changing the primary.
	alt.ID = "33"
	first.Serial, second.Serial, alt.Serial = "XYZ", "XYZ", "XYZ"
	snapshot := func(rows ...datGame) []*cm.Card {
		t.Helper()
		plan := Plan{Authority: "redump", PlatformName: "Sega - Mega CD & Sega CD", InputPath: "snapshot.dat"}
		incoming, _, err := buildV2(plan, bundleV2Games(rows), ImportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := cm.Validate(incoming); err != nil {
			t.Fatal(err)
		}
		return incoming
	}
	run := func(c *cm.Card) ([]byte, []byte) {
		t.Helper()
		incoming := snapshot(first, second, alt)
		if !slices.ContainsFunc(incoming, func(card *cm.Card) bool {
			d := card.Game.Discs[alt.Name]
			return d != nil && d.Hold != ""
		}) {
			t.Fatal("expected an orphan in the fresh snapshot")
		}
		cards, moves := refreshed(t, []*cm.Card{c}, incoming)
		if len(cards) != 1 || len(moves) != 0 || len(c.Game.Discs) != 3 || len(c.Game.Editions) != 1 || len(c.Game.Editions["base"].Releases) != 1 {
			t.Fatal("unexpected set or placement", cards, moves)
		}
		ed := c.Game.Editions["base"]
		if ed.DefaultRelease != name || ed.Releases[name] == nil {
			t.Fatal("lost original set", ed)
		}
		set := ed.Releases[name].DiscSet
		if set == nil || len(set.Discs) != 2 || set.Discs[0].Disc != first.Name || !slices.Equal(set.Discs[0].Alternatives, []string{alt.Name}) {
			t.Fatal(set)
		}
		if d := c.Game.Discs[alt.Name]; d.Hold != "" || d.Authority["entry_id"].Value != alt.ID {
			t.Fatal(d)
		}
		if f := c.Fingerprints.Items; len(f) != 3 || f[2].Disc != alt.Name || v2Field(f[2].Extra, "source", "entry_id") != alt.ID {
			t.Fatal(f)
		}
		g, f, err := cm.EncodeV2(c)
		if err != nil {
			t.Fatal(err)
		}
		got, err := yaml.Marshal(set)
		if err != nil || v2Field(set.Extra, "reviewed_alternatives", "rule") != pressingRule || !bytes.Equal(got, declaration) {
			t.Fatalf("changed declaration: %v\n%s\n%s", err, declaration, got)
		}
		return g, f
	}
	g, f := run(native)
	reread, err := cm.Decode(native.Folder, g, f)
	if err != nil {
		t.Fatal(err)
	}
	g2, f2 := run(reread)
	if !bytes.Equal(g, g2) || !bytes.Equal(f, f2) {
		t.Fatal("repeated refresh changed the reviewed alternative")
	}

	// A complete second pressing now overlaps one previously reviewed slot.
	// The unreviewed disc must not extend or duplicate the original release.
	another := refreshGame(second.Name+" (Alt)", "4", "d")
	another.Serial = "XYZ"
	cards, moves, conflicts, err := refreshV2([]*cm.Card{reread}, snapshot(first, second, alt, another))
	if err != nil || len(conflicts) != 1 || !strings.Contains(conflicts[0], "partially overlaps reviewed slots") || cards != nil || moves != nil {
		t.Fatal("expected review for overlapping set", conflicts, err)
	}
}
