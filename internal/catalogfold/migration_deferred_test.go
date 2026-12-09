package catalogfold

import (
	"os"
	"path/filepath"
	cm "rommeta/internal/catalogmodel"
	"testing"
)

func TestDeferredDiscMigrationReplay(t *testing.T) {
	root, dir := migrationFixture(t, false)
	folder := filepath.Join(dir, "Beyond")
	if err := os.Mkdir(folder, 0755); err != nil {
		t.Fatal(err)
	}
	migrationWrite(t, filepath.Join(folder, "game.yaml"), "title: Beyond\ndefault_release: Beyond (Disc 2)\nreleases: {'Beyond (Disc 2)': {}, retail: {}}\n")
	migrationWrite(t, filepath.Join(folder, "fingerprints.yaml"), "items: [{release: Beyond (Disc 2), file: {name: two.bin}}]\n")
	ctx := t.Context()
	legacy, err := cm.ReadPlatform(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := migrationDigest(t, dir)
	opts := MigrationOptions{DeferDiscReview: true, AssembleDiscSets: true}
	p, err := Migrate(ctx, root, "Console", opts)
	if err != nil || p.Revision == "" || len(p.Deferred) != 1 || p.Deferred[0] != "Beyond" || len(p.Assembled) > 0 {
		t.Fatal(p, err)
	}
	if _, err := Migrate(ctx, root, "Console", MigrationOptions{Apply: true, Revision: p.Revision, AssembleDiscSets: true}); err == nil {
		t.Fatal("accepted changed mode")
	}
	opts.Apply, opts.Revision = true, p.Revision
	done, err := Migrate(ctx, root, "Console", opts)
	if err != nil || !done.Published {
		t.Fatal(done, err)
	}
	after := migrationDigest(t, dir)
	cards, err := cm.ReadNativePlatform(dir)
	if err != nil {
		t.Fatal(err)
	}
	old, v := legacy[0], cards[0]
	if !v.HasDeferredDefault() || verifyDiscAssembly(old, v) != nil {
		t.Fatal("missing review")
	}
	v.Fingerprints.Items[0].Disc = "substituted"
	if verifyDiscAssembly(old, v) == nil {
		t.Fatal("accepted fingerprint drift")
	}
	v.Fingerprints.Items[0].Disc = "Beyond (Disc 2)"
	v.Game.Discs["Beyond (Disc 2)"].Hold = ""
	if verifyDiscAssembly(old, v) == nil {
		t.Fatal("accepted missing hold")
	}
	id := done.ID
	for _, step := range []struct{ action, want string }{{"undo", before}, {"redo", after}} {
		plan, err := PreviewReverse(ctx, root, id)
		if err != nil || !plan.Eligible {
			t.Fatal(plan, err)
		}
		rev, err := ApplyReverse(ctx, root, id, step.action, plan.Revision, "cli", false)
		if err != nil || !rev.Published || migrationDigest(t, dir) != step.want {
			t.Fatal(rev, err)
		}
		id = rev.ID
	}
}
