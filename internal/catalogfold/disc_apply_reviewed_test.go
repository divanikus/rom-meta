package catalogfold

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

func TestReviewedDiscExtensionRoundTrip(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprintf("packed=%v", packed), func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			writeFoldFile(t, filepath.Join(dir, "Orbit", "game.yaml"), `schema_version: 2
title: Orbit
default_edition: base
editions:
  base:
    default_release: Complete
    releases:
      Complete:
        title: Original title
        disc_set:
          discs:
            - {number: 1, disc: Orbit (Disc 1), label: "1"}
            - {number: 2, disc: Orbit (Disc 2), label: "2"}
          inference:
            rule: redump-local-disc-sequence-v1
            declaration_sha256: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
discs:
  Orbit (Disc 1): {}
  Orbit (Disc 2): {}
`)
			writeFoldFile(t, filepath.Join(dir, "Tour", "game.yaml"), `schema_version: 2
title: Tour
editions: {}
discs:
  Tour (Disc 0): {hold: disc fragment without an accepted set}
migration_review:
  source: deferred-discs-v1
  reasons: ['entry "Tour (Disc 0)": disc fragment without an accepted set']
`)
			const fp = "# keep exactly\nschema_version: 2\nitems: [{disc: Tour (Disc 0), file: {name: tour.bin}}]\n"
			writeFoldFile(t, filepath.Join(dir, "Tour", "fingerprints.yaml"), fp)
			if packed {
				catalogfstest.Pack(t, dir)
			}
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil {
				t.Fatal(err)
			}
			before := migrationDigest(t, dir)
			path := filepath.Join(t.TempDir(), "decisions.yaml")
			ctx := t.Context()
			body := fmt.Sprintf(`platform: Console
disc_sets:
- game: Orbit
  confirmed: true
  source_sha256: %s
  sets:
  - name: Complete
    expected_discs: 3
    discs:
    - {number: 0, optional: true, card: Tour, disc: Tour (Disc 0), source_sha256: %s}
    - {number: 1, disc: Orbit (Disc 1)}
    - {number: 2, disc: Orbit (Disc 2)}
`, dat.MigrationSource(cards[0]), dat.MigrationSource(cards[1]))
			for _, bad := range []string{strings.Replace(body, "optional: true", "optional: false", 1), strings.Replace(body, dat.MigrationSource(cards[1]), "stale", 1)} {
				migrationWrite(t, path, bad)
				if _, err := EditReviewedDiscs(ctx, root, "Console", path, "", false); err == nil {
					t.Fatal("invalid extension accepted")
				}
			}
			migrationWrite(t, path, body)
			plan, err := EditReviewedDiscs(ctx, root, "Console", path, "", false)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Published || plan.Deferred != 1 || plan.Sets != 1 || plan.Cost.Paths != 2 || !slices.Equal(plan.Cards, []string{"Orbit", "Tour"}) || migrationDigest(t, dir) != before {
				t.Fatal(plan)
			}
			done, err := EditReviewedDiscs(ctx, root, "Console", path, plan.Revision, true)
			if err != nil || !done.Published || done.ID == "" {
				t.Fatal(done, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			after := migrationDigest(t, dir)
			changed, err := cm.ReadNativePlatform(dir)
			if err != nil {
				t.Fatal(err)
			}
			release := changed[0].Game.Editions["base"].Releases["Complete"]
			slots := release.DiscSet.Discs
			_, register := changed[1].OriginalDocuments()
			if len(slots) != 3 || slots[0].Number != 0 || !slots[0].Optional || slots[0].Card != "Tour" || release.Title != "Original title" || string(register) != fp || changed[1].HasDeferredDiscs() {
				t.Fatal(release)
			}
			// The replay guard requires both participants, and only the new slot
			// and its inference declaration may differ on the pre-existing owner.
			old := map[string]*cm.Card{"Tour": cards[1]}
			now := map[string]*cm.Card{"Tour": changed[1]}
			if err := checkDiscExtension(cards[0], changed[0], nil, now); err == nil {
				t.Fatal("unselected donor")
			}
			raw, _ := changed[0].OriginalDocuments()
			altered, err := cm.Decode("Orbit", []byte(strings.Replace(string(raw), "Original title", "Other title", 1)), nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkDiscExtension(cards[0], altered, old, now); err == nil {
				t.Fatal("unrelated metadata change")
			}
			undo := reverseOnce(t, root, done.ID, "undo")
			if migrationDigest(t, dir) != before {
				t.Fatal("inexact undo")
			}
			reverseOnce(t, root, undo, "redo")
			if migrationDigest(t, dir) != after {
				t.Fatal("inexact redo")
			}
		})
	}
}
