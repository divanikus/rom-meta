package cataloghistory_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
)

func caseDirs(t *testing.T) (string, string, []string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("case-sensitive migration requires Linux")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console")
	cards := []string{"Orbit One", "Orbit one"}
	for i, card := range cards {
		name := filepath.Join(dir, card)
		if i > 0 {
			if _, err := os.Lstat(name); err == nil {
				t.Skip("case-insensitive test filesystem")
			}
		}
		if err := os.MkdirAll(name, 0755); err != nil {
			t.Fatal(err)
		}
		for file, data := range map[string]string{
			"game.yaml":         "title: " + card + "\nreleases: {retail: {}}\n",
			"fingerprints.yaml": "items: [{release: retail, file: {name: '" + card + ".bin'}}]\n",
			"original.txt":      card,
		} {
			if err := os.WriteFile(filepath.Join(name, file), []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root, dir, cards
}

func TestMigrationCaseSensitiveCards(t *testing.T) {
	root, dir, _ := caseDirs(t)
	ctx := t.Context()
	digest := func() string {
		t.Helper()
		tree, err := catalogtxn.InspectPayload(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		return tree.ContentDigest()
	}
	before := digest()
	p, err := catalogfold.Migrate(ctx, root, "Console", catalogfold.MigrationOptions{})
	if err != nil || p.Cards != 2 || p.Revision == "" {
		t.Fatal(p, err)
	}
	done, err := catalogfold.Migrate(ctx, root, "Console", catalogfold.MigrationOptions{Apply: true, Revision: p.Revision})
	if err != nil || !done.Published {
		t.Fatal(done, err)
	}
	after := digest()
	if before == after {
		t.Fatal("no change")
	}
	idle, err := catalogfold.Migrate(ctx, root, "Console", catalogfold.MigrationOptions{})
	if err != nil || !idle.Noop || idle.Native != 2 {
		t.Fatal(idle, err)
	}
	id := done.ID
	for _, step := range []struct{ action, want string }{{"undo", before}, {"redo", after}} {
		preview, err := catalogfold.PreviewReverse(ctx, root, id)
		if err != nil || !preview.Eligible {
			t.Fatal(preview, err)
		}
		r, err := catalogfold.ApplyReverse(ctx, root, id, step.action, preview.Revision, "cli", false)
		if err != nil || !r.Published || digest() != step.want {
			t.Fatal(r, err)
		}
		id = r.ID
	}
	if err := os.Rename(filepath.Join(dir, "Orbit One"), filepath.Join(dir, "orbit ONE")); err != nil {
		t.Fatal(err)
	}
	if preview, err := catalogfold.PreviewReverse(ctx, root, id); err == nil && preview.Eligible {
		t.Fatal("accepted a renamed case alias")
	}
}

func TestMigrationCaseSensitiveHistory(t *testing.T) {
	_, dir, cards := caseDirs(t)
	inspect := func() catalogtxn.Tree {
		t.Helper()
		tree, err := catalogtxn.InspectPayload(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	tree := inspect()
	if cataloghistory.CheckTreeNames(tree) == nil || cataloghistory.CheckMigrationNames(dir, tree, cards[:1]) == nil {
		t.Fatal("extended exception to ordinary or partial history")
	}
	if err := cataloghistory.CheckMigrationNames(dir, tree, cards); err != nil {
		t.Fatal(err)
	}
	if err := cataloghistory.CheckMigrationNames(dir, tree, []string{cards[0], "orbit ONE"}); err == nil {
		t.Fatal("accepted missing spelling")
	}
	for _, name := range []string{"orbit ONE", "Orbit One/GAME.YAML", "Orbit one/ORIGINAL.TXT"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("alias"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := cataloghistory.CheckMigrationNames(dir, inspect(), cards); err == nil {
			t.Fatal("accepted non-card or nested case alias", name)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
}
