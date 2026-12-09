package catalogfold

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

// Both releases share the physical default. Original already boots from
// another disc, regardless of which release the reviewer selects.
func defaultMigrationFixture(t *testing.T, packed, existingOnly bool, selected string) (root, dir, review, data string, legacy *cm.Card) {
	t.Helper()
	root = t.TempDir()
	dir = filepath.Join(root, "platforms", "Console")
	game := `title: Orbit
default_release: Orbit (Disc 1)
releases:
  Orbit (Disc 1): {}
  Orbit (Disc 2): {}
  Orbit (Disc 2) (Rev 1): {}
disc_sets:
  Original:
    boot: 2
    discs:
      - {number: 1, preferred: Orbit (Disc 1)}
      - {number: 2, preferred: Orbit (Disc 2)}
`
	if existingOnly {
		game += `  Revision:
    discs:
      - {number: 1, preferred: Orbit (Disc 1)}
      - {number: 2, preferred: Orbit (Disc 2) (Rev 1)}
`
	}
	writeFoldFile(t, filepath.Join(dir, "Orbit", "game.yaml"), game)
	writeFoldFile(t, filepath.Join(dir, "Orbit", "fingerprints.yaml"), `items:
  - {release: Orbit (Disc 1), file: {name: one.bin}}
  - {release: Orbit (Disc 2), file: {name: two.bin}}
  - {release: Orbit (Disc 2) (Rev 1), file: {name: rev.bin}}
`)
	if packed {
		catalogfstest.Pack(t, dir)
	}
	cards, err := cm.ReadPlatform(dir)
	if err != nil {
		t.Fatal(err)
	}
	legacy = cards[0]
	draft, err := dat.MigrationReviewTemplate("Console", cards, false)
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Rows []struct {
			Source string `yaml:"source_sha256"`
		} `yaml:"disc_sets"`
	}
	if err := yaml.Unmarshal(draft, &input); err != nil || len(input.Rows) != 1 {
		t.Fatal(err, string(draft))
	}
	data = fmt.Sprintf(`platform: Console
editions: [{from: Orbit, game: Orbit, edition: collection}]
disc_sets:
  - game: Orbit
    source_sha256: %s
    confirmed: true
    default_release: %s
`, input.Rows[0].Source, selected)
	if !existingOnly {
		data += `    sets:
      - name: Revision
        expected_discs: 2
        discs:
          - {number: 1, disc: Orbit (Disc 1)}
          - {number: 2, disc: Orbit (Disc 2) (Rev 1)}
`
	}
	review = filepath.Join(t.TempDir(), "review.yaml")
	migrationWrite(t, review, data)
	return
}

func TestMigrationDefaultRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, selected, other string
		packed, existingOnly  bool
		assembled             int
	}{
		{"choose-existing", "Original", "Revision", false, false, 1},
		{"choose-new", "Revision", "Original", true, false, 1},
		{"default-only", "Revision", "Original", false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, dir, review, data, legacy := defaultMigrationFixture(t, tc.packed, tc.existingOnly, tc.selected)
			ctx := t.Context()
			before := migrationDigest(t, dir)
			opts := MigrationOptions{ReviewPath: review, AssembleDiscSets: true}
			for _, incomplete := range []string{
				strings.Replace(data, "    default_release: "+tc.selected+"\n", "", 1),
				strings.Replace(data, "confirmed: true", "confirmed: false", 1),
			} {
				migrationWrite(t, review, incomplete)
				held, err := Migrate(ctx, root, "Console", opts)
				if err != nil || len(held.Holds) == 0 || held.Revision != "" || len(held.Defaults) != 0 || migrationDigest(t, dir) != before {
					t.Fatal("expected a pending choice", held, err)
				}
			}
			migrationWrite(t, review, data)
			p, err := Migrate(ctx, root, "Console", opts)
			if err != nil || p.Revision == "" || len(p.Defaults) != 1 || len(p.Assembled) != tc.assembled {
				t.Fatal(p, err)
			}
			d := p.Defaults[0]
			if d.Platform != "Console" || d.Card != "Orbit" || d.Status != "default" || d.Name != tc.selected || d.DefaultDisc != "Orbit (Disc 1)" || !slices.Equal(d.DefaultOwners, []string{"Original", "Revision"}) {
				t.Fatal(d)
			}
			opts.Apply, opts.Revision = true, p.Revision
			migrationWrite(t, review, strings.Replace(data, "default_release: "+tc.selected, "default_release: "+tc.other, 1))
			if _, err := Migrate(ctx, root, "Console", opts); err == nil || !strings.Contains(err.Error(), "stale") || migrationDigest(t, dir) != before {
				t.Fatal("default choice drift", err)
			}
			migrationWrite(t, review, data)
			done, err := Migrate(ctx, root, "Console", opts)
			if err != nil || !done.Published {
				t.Fatal(done, err)
			}
			if err := os.Remove(review); err != nil {
				t.Fatal(err)
			}
			after := migrationDigest(t, dir)
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil {
				t.Fatal(err)
			}
			native := cards[0]
			if edition, release, ok := native.Default(); !ok || edition != "collection" || release != tc.selected || len(native.Fingerprints.Items) != 3 {
				t.Fatal(edition, release, ok)
			}
			ed := native.Game.Editions["collection"]
			original := ed.Releases["Original"].DiscSet
			if original.Boot == nil || *original.Boot != 2 || ed.Releases["Revision"].DiscSet.Boot != nil {
				t.Fatal("choice changed boot")
			}
			ed.DefaultRelease = tc.other
			if err := verifyDiscAssembly(legacy, native); err == nil {
				t.Fatal("retargeted default accepted")
			}
			ed.DefaultRelease = tc.selected
			original.Boot = nil
			if err := verifyDiscAssembly(legacy, native); err == nil {
				t.Fatal("changed boot accepted")
			}
			boot := 2
			original.Boot = &boot
			ed.Releases["Unexpected"] = ed.Releases["Original"]
			if err := verifyDiscAssembly(legacy, native); err == nil {
				t.Fatal("unexpected owner accepted")
			}
			delete(ed.Releases, "Unexpected")
			if err := verifyDiscAssembly(legacy, native); err != nil {
				t.Fatal(err)
			}
			delete(native.Game.Extra, "default_review")
			if err := verifyDiscAssembly(legacy, native); err == nil {
				t.Fatal("missing default review accepted")
			}
			undo := reverseOnce(t, root, done.ID, "undo")
			if migrationDigest(t, dir) != before {
				t.Fatal("inexact undo")
			}
			if tc.packed {
				recoverInterruptedInverse(t, root, undo, 3)
			} else {
				reverseOnce(t, root, undo, "redo")
			}
			if migrationDigest(t, dir) != after {
				t.Fatal("inexact redo")
			}
		})
	}
}
