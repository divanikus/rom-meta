package catalogfold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

// The first card is the donor. The second keeps the logical set. The donor
// may have its own retail game and unrelated fingerprints.
func TestMigrationCompanionRoundTrip(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprintf("packed=%v", packed), func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			first := "Orbit (Disc 1)"
			second := "Guide (Disc 2)"
			peer := "title: Guide\ndefault_release: " + second + "\nreleases:\n  " + second + ": {}\n"
			if packed {
				peer = "title: Guide\ndefault_release: retail\nreleases:\n  retail: {}\n  " + second + ": {}\n"
			}
			writeFoldFile(t, filepath.Join(dir, "Guide", "game.yaml"), peer)
			writeFoldFile(t, filepath.Join(dir, "Guide", "fingerprints.yaml"), "items:\n  - {release: Guide (Disc 2), file: {name: guide.bin}}\n")
			writeFoldFile(t, filepath.Join(dir, "Orbit", "game.yaml"), "title: Orbit\ndefault_release: "+first+"\nreleases:\n  "+first+": {}\n")
			if packed {
				catalogfstest.Pack(t, dir)
			}
			before := migrationDigest(t, dir)
			legacy, err := cm.ReadPlatform(dir)
			if err != nil {
				t.Fatal(err)
			}
			old := map[string]*cm.Card{"Guide": legacy[0], "Orbit": legacy[1]}
			review := filepath.Join(t.TempDir(), "review.yaml")
			src := dat.MigrationSource(legacy[0])
			body := fmt.Sprintf(`platform: Console
disc_sets:
  - game: Orbit
    source_sha256: %s
    confirmed: true
    sets:
      - name: Complete
        expected_discs: 2
        discs:
          - {number: 1, disc: Orbit (Disc 1)}
          - {number: 2, card: Guide, source_sha256: %s, disc: Guide (Disc 2), optional: true}
`, dat.MigrationSource(legacy[1]), src)
			ctx := t.Context()
			opts := MigrationOptions{ReviewPath: review, AssembleDiscSets: true}
			for _, bad := range []string{
				strings.Replace(body, src, "stale", 1),
				strings.Replace(body, "card: Guide, ", "", 1),
				strings.Replace(body, "card: Guide", "card: Missing", 1),
				strings.Replace(body, "card: Guide", "card: Orbit", 1),
				strings.Replace(body, "number: 2", "number: 3", 1),
				strings.Replace(body, "optional: true", "main: true", 1),
				strings.Replace(body, second, "retail", 1),
				body + "  - game: Guide\n    confirmed: true\n    source_sha256: " + src + "\n    standalone: [Guide (Disc 2)]\n",
			} {
				migrationWrite(t, review, bad)
				plan, err := Migrate(ctx, root, "Console", opts)
				if err == nil && (plan.Revision != "" || len(plan.Holds) != 2) || migrationDigest(t, dir) != before {
					t.Fatal("invalid group", plan, err)
				}
			}
			migrationWrite(t, review, strings.Replace(body, "confirmed: true", "confirmed: false", 1))
			plan, err := Migrate(ctx, root, "Console", opts)
			if err != nil || len(plan.Holds) != 2 || plan.Revision != "" {
				t.Fatal(plan, err)
			}
			migrationWrite(t, review, body)
			plan, err = Migrate(ctx, root, "Console", opts)
			if err != nil || plan.Revision == "" || plan.Converted != 2 || len(plan.Assembled) != 1 || plan.Assembled[0].Members[1].Card != "Guide" {
				t.Fatal(plan, err)
			}
			opts.Apply, opts.Revision = true, plan.Revision
			migrationWrite(t, review, strings.Replace(body, "optional: true", "optional: false", 1))
			if _, err = Migrate(ctx, root, "Console", opts); err == nil || migrationDigest(t, dir) != before {
				t.Fatal("accepted stale choice")
			}
			migrationWrite(t, review, body)
			done, err := Migrate(ctx, root, "Console", opts)
			if err != nil || !done.Published {
				t.Fatal(done, err)
			}
			if err = os.Remove(review); err != nil {
				t.Fatal(err)
			}
			after := migrationDigest(t, dir)
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil {
				t.Fatal(err)
			}
			if cards[0].Fingerprints.Items[0].Disc != second || cards[1].Game.Discs[second] != nil || cards[0].Game.Discs[second] == nil {
				t.Fatal("wrong physical owner")
			}
			if packed {
				if _, key, ok := cards[0].Default(); !ok || key != "retail" {
					t.Fatal("independent release lost")
				}
			} else if cards[0].Game.Extra["legacy_default_release"].Value != second || len(cards[0].Game.Editions) != 0 {
				t.Fatal("technical default lost")
			}
			check := func(ok bool) {
				t.Helper()
				verified, err := dat.VerifyCrossReviews(old, cards)
				if ok != (err == nil && len(verified) == 2) {
					t.Fatal(verified, err)
				}
			}
			check(true)
			cards[0].Fingerprints.Items[0].Disc = "other"
			check(false)
			cards[0].Fingerprints.Items[0].Disc = second
			ds := cards[1].Game.Editions["base"].Releases["Complete"].DiscSet
			ds.Discs[1].Optional = false
			check(false)
			ds.Discs[1].Optional = true
			marker := ds.Extra["inference"]
			delete(ds.Extra, "inference")
			check(false)
			ds.Extra["inference"] = marker
			check(true)
			undo := reverseOnce(t, root, done.ID, "undo")
			if migrationDigest(t, dir) != before {
				t.Fatal("undo")
			}
			if packed {
				recoverInterruptedInverse(t, root, undo, 3)
			} else {
				reverseOnce(t, root, undo, "redo")
			}
			if migrationDigest(t, dir) != after {
				t.Fatal("redo")
			}
		})
	}
}
