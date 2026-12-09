package catalogfold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
	"rommeta/internal/discreview"
)

func TestPartialDiscHistoryRecovery(t *testing.T) {
	for _, layout := range []string{"packed", "loose"} {
		t.Run(layout, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			const key = "Orbit (Disc 1) (Beta) (2000-01-02)"
			game := strings.Replace(editOrbitGame, "migration_review:", "  "+key+": {hold: disc fragment without an accepted set}\nmigration_review:", 1)
			game = strings.Replace(game, "  reasons:\n", "  reasons:\n    - 'entry \""+key+"\": disc fragment without an accepted set'\n", 1)
			writeFoldFile(t, filepath.Join(dir, "_platform.yaml"), "schema_version: 2\nname: Console\n")
			writeFoldFile(t, filepath.Join(dir, "Orbit", "game.yaml"), game)
			writeFoldFile(t, filepath.Join(dir, "Orbit", "fingerprints.yaml"), editOrbitFP)
			if layout == "packed" {
				catalogfstest.Pack(t, dir)
			}
			before := migrationDigest(t, dir)
			report, err := discreview.Plan(root, []string{"Console"}, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			form, err := discreview.DraftTemplate(report)
			if err != nil || !strings.Contains(string(form), "remaining_discs:") || !strings.Contains(string(form), "confirmed: false") {
				t.Fatal(err, string(form), report.Cards[0].DraftIssue)
			}
			path := filepath.Join(t.TempDir(), "decisions.yaml")
			migrationWrite(t, path, string(form))
			ctx := t.Context()
			if _, err := EditReviewedDiscs(ctx, root, "Console", path, "", false); err == nil {
				t.Fatal("unconfirmed draft accepted")
			}
			migrationWrite(t, path, strings.Replace(string(form), "confirmed: false", "confirmed: true", 1))
			p, err := EditReviewedDiscs(ctx, root, "Console", path, "", false)
			if err != nil || p.Partial != 1 || p.Deferred != 0 || p.Sets != 1 || len(p.Remaining["Orbit"]) != 1 || p.Remaining["Orbit"][0] != key || migrationDigest(t, dir) != before {
				t.Fatal(err, p)
			}
			done, err := EditReviewedDiscs(ctx, root, "Console", path, p.Revision, true)
			if err != nil || !done.Published {
				t.Fatal(err, done)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			after := migrationDigest(t, dir)
			remain, err := discreview.Plan(root, []string{"Console"}, "", nil)
			if err != nil || remain.Fragments != 1 || remain.Defaults != 0 || remain.Cards[0].Fragments[0].Key != key || after == before {
				t.Fatal(err, remain)
			}
			undo := interruptMetadata(t, root, "undo", done.ID, "last", "published_unfinalized")
			finishInterrupted(t, root, undo)
			if migrationDigest(t, dir) != before {
				t.Fatal("inexact undo")
			}
			redo := interruptMetadata(t, root, "redo", undo.ID, "last", "published_unfinalized")
			finishInterrupted(t, root, redo)
			if migrationDigest(t, dir) != after {
				t.Fatal("inexact redo")
			}
		})
	}
}
