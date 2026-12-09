package catalogfold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
	"rommeta/internal/taskprogress"
)

// Exercise an optional slot on the parent and two independently published
// add-on volumes in one transaction. The third card is a valid but unrelated
// target, so retargeting is distinguishable from a missing parent.
func addonMigrationFixture(t *testing.T, packed bool) (root, dir, review, data string) {
	t.Helper()
	root = t.TempDir()
	dir = filepath.Join(root, "platforms", "Console")
	for _, name := range []string{"Orbit", "Voices"} {
		writeFoldFile(t, filepath.Join(dir, name, "game.yaml"), fmt.Sprintf(`title: %[1]s
default_release: %[1]s (Disc 1)
releases:
  %[1]s (Disc 1): {title: %[1]s}
  %[1]s (Disc 2): {title: %[1]s}
`, name))
		writeFoldFile(t, filepath.Join(dir, name, "fingerprints.yaml"), fmt.Sprintf(`items:
  - {release: "%[1]s (Disc 1)", file: {name: "%[1]s-1.bin"}}
  - {release: "%[1]s (Disc 2)", file: {name: "%[1]s-2.bin"}}
`, name))
	}
	writeFoldFile(t, filepath.Join(dir, "Spare", "game.yaml"), "title: Spare\nreleases: {retail: {}}\n")
	if packed {
		catalogfstest.Pack(t, dir)
	}
	cards, err := cm.ReadPlatform(dir)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := dat.MigrationReviewTemplate("Console", cards, false)
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Rows []struct {
			Game   string
			Source string `yaml:"source_sha256"`
		} `yaml:"disc_sets"`
	}
	if err := yaml.Unmarshal(draft, &input); err != nil || len(input.Rows) != 2 || input.Rows[0].Game != "Orbit" || input.Rows[1].Game != "Voices" {
		t.Fatal(err, string(draft))
	}
	data = fmt.Sprintf(`platform: Console
editions: [{from: Voices, game: Voices, edition: supplement}]
disc_sets:
  - game: Orbit
    source_sha256: %s
    confirmed: true
    sets:
      - name: Orbit
        expected_discs: 2
        discs:
          - {number: 1, disc: Orbit (Disc 1)}
          - {number: 2, disc: Orbit (Disc 2), optional: true}
  - game: Voices
    source_sha256: %s
    confirmed: true
    addon_for: {card: Orbit, releases: [Voices (Disc 1), Voices (Disc 2)]}
`, input.Rows[0].Source, input.Rows[1].Source)
	review = filepath.Join(t.TempDir(), "review.yaml")
	migrationWrite(t, review, data)
	return
}

func TestMigrationAddonOptionalRoundTrip(t *testing.T) {
	for _, layout := range []string{"loose", "packed"} {
		t.Run(layout, func(t *testing.T) {
			root, dir, review, data := addonMigrationFixture(t, layout == "packed")
			ctx := t.Context()
			before := migrationDigest(t, dir)
			legacy, err := cm.ReadPlatform(dir)
			if err != nil {
				t.Fatal(err)
			}
			opts := MigrationOptions{ReviewPath: review, AssembleDiscSets: true}
			p, err := Migrate(ctx, root, "Console", opts)
			if err != nil || p.Revision == "" || len(p.Addons) != 2 || len(p.Assembled) != 1 || len(p.Standalone) != 0 || len(p.Assembled[0].Members) != 2 || !p.Assembled[0].Members[1].Optional || p.Assembled[0].Members[0].Optional {
				t.Fatal(p, err)
			}
			for _, d := range p.Addons {
				if d.Card != "Voices" || d.AddonFor != "Orbit" || d.Platform != "Console" || d.Status != "addon" {
					t.Fatal(d)
				}
			}
			opts.Apply, opts.Revision = true, p.Revision
			for _, change := range []string{strings.Replace(data, "card: Orbit", "card: Spare", 1), strings.Replace(data, "optional: true", "optional: false", 1)} {
				migrationWrite(t, review, change)
				if _, err := Migrate(ctx, root, "Console", opts); err == nil || !strings.Contains(err.Error(), "stale") || migrationDigest(t, dir) != before {
					t.Fatal("review drift", err)
				}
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
			addon := cards[2]
			if addon.Game.AddonFor == nil || addon.Game.AddonFor.Card != "Orbit" || addon.Game.SchemaVersion != 3 || len(addon.Game.Editions["supplement"].Releases) != 2 || len(addon.Fingerprints.Items) != 2 || !cards[0].Game.Editions["base"].Releases["Orbit"].DiscSet.Discs[1].Optional {
				t.Fatal(addon.Game)
			}
			// Even another existing parent and well-formed alternate metadata
			// cannot stand in for the recorded declaration and original owners.
			addon.Game.AddonFor.Card = "Spare"
			if err := verifyDiscAssembly(legacy[2], addon); err == nil {
				t.Fatal("retargeted add-on accepted")
			}
			addon.Game.AddonFor.Card = "Orbit"
			addon.Game.Editions["supplement"].Releases["Voices (Disc 2)"].Title = "Altered"
			if err := verifyDiscAssembly(legacy[2], addon); err == nil {
				t.Fatal("changed volume accepted")
			}
			cards[0].Game.Editions["base"].Releases["Orbit"].DiscSet.Discs[1].Optional = false
			if err := verifyDiscAssembly(legacy[0], cards[0]); err == nil {
				t.Fatal("changed slot accepted")
			}
			idle, err := Migrate(ctx, root, "Console", MigrationOptions{})
			if err != nil || !idle.Noop || idle.Native != 3 {
				t.Fatal(idle, err)
			}
			undo := reverseOnce(t, root, done.ID, "undo")
			if migrationDigest(t, dir) != before {
				t.Fatal("inexact undo")
			}
			if layout == "loose" {
				reverseOnce(t, root, undo, "redo")
			} else {
				recoverInterruptedInverse(t, root, undo, 3)
			}
			if migrationDigest(t, dir) != after {
				t.Fatal("inexact redo")
			}
		})
	}
}

// A manual edit can bypass the writer lock. Changing the parent after the
// projection but before publication must not replace it with a staged copy.
func TestMigrationAddonParentDrift(t *testing.T) {
	root, dir, review, _ := addonMigrationFixture(t, false)
	opts := MigrationOptions{ReviewPath: review}
	p, err := Migrate(t.Context(), root, "Console", opts)
	if err != nil || p.Revision == "" {
		t.Fatal(p, err)
	}
	opts.Apply, opts.Revision = true, p.Revision
	var edited string
	opts.Progress = func(s taskprogress.Snapshot) {
		if s.Stage == "stage" && edited == "" {
			migrationWrite(t, filepath.Join(dir, "Orbit", "game.yaml"), "title: Replacement\nreleases: {retail: {}}\n")
			edited = migrationDigest(t, dir)
		}
	}
	done, err := Migrate(t.Context(), root, "Console", opts)
	if err == nil || !strings.Contains(err.Error(), "changed during apply") || done.Published || edited == "" || migrationDigest(t, dir) != edited {
		t.Fatal(done, err)
	}
}
