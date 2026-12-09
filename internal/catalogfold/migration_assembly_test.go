package catalogfold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

func TestMigrationVerifyDiscAssembly(t *testing.T) {
	old, err := cm.Decode("Orbit", []byte(`title: Orbit
default_release: Orbit (Disc 1)
releases:
  Orbit (Disc 1): {regions: [USA], authority: {source: redump, entry_name: "Orbit (Disc 1)"}}
  Orbit (Disc 2): {regions: [USA], authority: {source: redump, entry_name: "Orbit (Disc 2)"}}
`), []byte(`items:
  - {release: "Orbit (Disc 1)", file: {name: one.bin, sha1: '1111111111111111111111111111111111111111'}}
  - {release: "Orbit (Disc 2)", file: {name: two.bin, sha1: '2222222222222222222222222222222222222222'}}
`))
	if err != nil {
		t.Fatal(err)
	}
	resolved, _, err := dat.AssembleMigrationDiscs(old)
	if err != nil {
		t.Fatal(err)
	}
	native, err := cm.PreviewV2(resolved, []cm.EditionPlacement{{Game: "Orbit", From: "Orbit", Edition: "original"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyDiscAssembly(old, native); err != nil {
		t.Fatal(err)
	}
	releases := native.Game.Editions["original"].Releases
	set := releases["Orbit"].DiscSet
	set.Discs[0].Disc, set.Discs[1].Disc = set.Discs[1].Disc, set.Discs[0].Disc
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("slot swap accepted")
	}
	set.Discs[0].Disc, set.Discs[1].Disc = set.Discs[1].Disc, set.Discs[0].Disc
	delete(set.Extra, "inference")
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("missing assembly provenance accepted")
	}
	delete(releases, "Orbit")
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("missing set accepted")
	}
}

func TestMigrationAssemblyOptionPinsRevision(t *testing.T) {
	root, _ := migrationFixture(t, true)
	regular, err := Migrate(t.Context(), root, "Console", MigrationOptions{})
	if err != nil || regular.Revision == "" {
		t.Fatal(regular, err)
	}
	opt, err := Migrate(t.Context(), root, "Console", MigrationOptions{AssembleDiscSets: true})
	if err != nil || opt.Revision == "" || opt.Revision == regular.Revision || len(opt.Assembled) > 0 {
		t.Fatal(opt, err)
	}
	if _, err := Migrate(t.Context(), root, "Console", MigrationOptions{Apply: true, Revision: regular.Revision, AssembleDiscSets: true}); err == nil {
		t.Fatal("assembly option drift accepted")
	}
}

func TestMigrationVerifyReviewedAssembly(t *testing.T) {
	old, err := cm.Decode("Orbit", []byte(`title: Orbit
default_release: Orbit (Disc 1)
releases:
  Orbit (Disc 1): {}
  Orbit (Disc 1) (Alt): {}
  Orbit (Disc 2): {}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := dat.MigrationReviewTemplate("Console", []*cm.Card{old}, true)
	if err != nil {
		t.Fatal(err)
	}
	header, _, ok := strings.Cut(string(draft), "confirmed: false")
	if !ok {
		t.Fatal(string(draft))
	}
	review := filepath.Join(t.TempDir(), "review.yaml")
	data := header + `confirmed: true
      sets:
        - name: Orbit
          expected_discs: 2
          boot: 2
          discs:
            - {number: 1, disc: Orbit (Disc 1), alternatives: [Orbit (Disc 1) (Alt)]}
            - {number: 2, disc: Orbit (Disc 2)}
`
	if err := os.WriteFile(review, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	choices, err := dat.LoadMigrationReview(review, "Console", []*cm.Card{old})
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := choices.ResolveDiscs(old, true)
	if err != nil {
		t.Fatal(err)
	}
	native, err := cm.PreviewV2(next, []cm.EditionPlacement{{From: "Orbit", Game: "Orbit", Edition: "original"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyDiscAssembly(old, native); err != nil {
		t.Fatal(err)
	}
	ds := native.Game.Editions["original"].Releases["Orbit"].DiscSet
	*ds.Boot = 1
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("boot drift accepted")
	}
	*ds.Boot = 2
	slot := &ds.Discs[0]
	slot.Disc, slot.Alternatives[0] = slot.Alternatives[0], slot.Disc
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("pressing swap accepted")
	}
}
