package catalogfold

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFoldReportsOnlyPublishedPlatformsAfterFailure(t *testing.T) {
	for _, mode := range []string{"read error", "cancel", "staged review error"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			webPlanFixture(t, root)
			for _, name := range []string{"Alpha", "Beta"} {
				for _, region := range []string{"USA", "Japan"} {
					key := name + " (" + region + ")"
					id := map[string]string{"Alpha": "91", "Beta": "92"}[name]
					writeFoldGame(t, root, "Other", key, key, name, id)
				}
			}
			if mode == "read error" {
				writeFoldFile(t, filepath.Join(root, "platforms", "Other", "Broken", "game.yaml"), "title: [unterminated\n")
			}
			other := filepath.Join(root, "platforms", "Other")
			before := mameTree(t, other)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var reported []PlatformResult
			opts := Options{
				Context: ctx, DataRoot: root, Apply: true, KeepBackup: true,
				OnPlatformResult: func(p PlatformResult) {
					reported = append(reported, p)
					if mode == "cancel" {
						cancel()
					}
				},
			}
			reviewErr := errors.New("second decision failed")
			if mode == "staged review error" {
				opts.Apply = false
				opts.Review = func(prompt ReviewPrompt) (ReviewDecision, error) {
					if prompt.Group.Platform == "Other" && prompt.Index == 2 {
						return ReviewSkip, reviewErr
					}
					return ReviewApply, nil
				}
			}
			got, err := Fold(opts)
			if err == nil || mode == "cancel" && !errors.Is(err, context.Canceled) || mode == "staged review error" && !errors.Is(err, reviewErr) {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.PlatformCount != 2 || len(got.PlatformResults) != 1 || !reflect.DeepEqual(got.PlatformResults, reported) ||
				got.PlatformResults[0].Platform != "Console" || got.GameCount != 2 || got.AppliedGroupCount != 1 ||
				len(got.Groups) != 1 || !got.Groups[0].Applied || len(got.Backups) != 1 {
				t.Fatalf("published fold missing or staged changes counted: %+v, error %v", got, err)
			}
			if _, err := os.Stat(filepath.Join(root, "platforms", "Console", got.Groups[0].Merge[0].Folder)); !os.IsNotExist(err) {
				t.Fatalf("first platform did not commit: %v", err)
			}
			if !reflect.DeepEqual(before, mameTree(t, other)) {
				t.Fatal("failed platform changed")
			}
		})
	}
}

func TestVisualPlanReportsOrdinaryCommitBeforeMAMEFailure(t *testing.T) {
	root, old := mameFixture(t, false, nil)
	writeFoldGame(t, root, "Arcade", "Other (USA)", "other_us", "Other", "999")
	writeFoldGame(t, root, "Arcade", "Other (Japan)", "other_jp", "Other", "999")
	p, err := BuildPlan(Options{DataRoot: root, Platform: "Arcade"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var decisions []Decision
	var removed string
	for _, pg := range p.Groups {
		if pg.Status != "ready" {
			continue
		}
		if pg.Group.NativeDigest == "" {
			removed = pg.Group.Merge[0].Folder
		}
		decisions = append(decisions, Decision{ID: pg.ID, Revision: pg.Revision, Action: "merge"})
	}
	if len(decisions) < 2 || removed == "" || p.mame == nil {
		t.Fatalf("missing mixed plan: %+v", p.Groups)
	}
	// The staged MAME review disappears after planning. The live cards and
	// bindings are untouched, so prevalidation and the ordinary swap succeed.
	if err := os.Rename(filepath.Join(p.mame.work, "review", "review.json"), filepath.Join(p.mame.work, "lost-review.json")); err != nil {
		t.Fatal(err)
	}
	result, err := p.ApplyWithBackup(context.Background(), decisions, true)
	if err == nil || result.Applied != 1 || result.KeptSeparate != 0 || len(result.Backups) != 1 {
		t.Fatalf("ordinary commit not reported correctly: %+v, error %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(root, "platforms", "Arcade", removed)); !os.IsNotExist(err) {
		t.Fatalf("ordinary merge not published: %v", err)
	}
	if _, err := os.Stat(filepath.Join(result.Backups[0], removed, "game.yaml")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(old.Bindings, readMAMEBindings(t, root, old.Snapshot)) {
		t.Fatal("failed MAME step modified the binding table")
	}
}

func TestIgnoreAlreadyRecordedEvidenceSkipsUnchangedDecision(t *testing.T) {
	root := t.TempDir()
	webPlanFixture(t, root)
	preview, err := Fold(Options{DataRoot: root, Platform: "Console"})
	if err != nil || len(preview.Groups) != 1 {
		t.Fatal(preview, err)
	}
	first := preview.Groups[0]
	if err := ignoreGroupEvidence(root, &first); err != nil || !first.Ignored || first.IgnoreFileCount != 1 {
		t.Fatal(first, err)
	}
	again := preview.Groups[0]
	if err := ignoreGroupEvidence(root, &again); err != nil || !again.Skipped || again.Ignored || again.IgnoreFileCount != 0 {
		t.Fatal(again, err)
	}
}
