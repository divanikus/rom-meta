package catalogfold

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
)

func TestScopedPublicationWithUnrelatedCaseSiblings(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires distinct Linux card roots")
	}
	root, dir := nativeFixture(t, false)
	for _, n := range []string{"Neighbor", "neighbor"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			t.Skip("case-insensitive filesystem")
		}
		writeFoldFile(t, filepath.Join(dir, n, "game.yaml"), "schema_version: 2\ntitle: "+n+"\ndefault_edition: base\neditions: {base: {default_release: EU, releases: {EU: {title: "+n+"}}}}\n")
		writeFoldFile(t, filepath.Join(dir, n, "fingerprints.yaml"), "schema_version: 2\nitems: [{edition: base, release: EU, file: {name: "+n+".bin}}]\n")
	}
	edit := func(n string) (MutationResult, error) {
		return CardMutation(t.Context(), root, "Console", "web", "edit", n, true, true, func(stage string) error {
			p := filepath.Join(stage, "platforms", "Console", n, "game.yaml")
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(p, append(b, []byte("# change\n")...), 0644)
		})
	}
	result, err := edit("One")
	if err != nil || !result.Published {
		t.Fatal(result, err)
	}
	undo := reverseOnce(t, root, result.ID, "undo")
	reverseOnce(t, root, undo, "redo")
	for _, n := range []string{"Neighbor", "neighbor"} {
		if r, err := edit(n); err == nil || r.Published || !strings.Contains(err.Error(), "case collision") {
			t.Fatal("expected blocked case sibling", r, err)
		}
	}
}

func TestProviderStageFilter(t *testing.T) {
	art := ProviderStageFilter("igdb", "artwork")
	meta := ProviderStageFilter("igdb", "metadata")
	for name, want := range map[string]bool{
		"C/media/cover.igdb.jpg": true, "C/artwork.igdb.zip": true,
		"C/media/cover.other.jpg": false, "C/artwork.other.zip": false,
		"C/video.igdb.zip": false, "C/media/video.igdb.mp4": false,
	} {
		if art(name) != want || meta(name) {
			t.Errorf("wrong provider scope for %s", name)
		}
	}
	if !art("C/metadata.zip") || !meta("C/game.yaml") {
		t.Fatal("missing card metadata")
	}
}

func TestScopedPublicationLeavesNeighborInPlace(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(map[bool]string{true: "packed", false: "loose"}[packed], func(t *testing.T) {
			root, dir := nativeFixture(t, false)
			shot := "media/cover.igdb.jpg"
			writeFoldFile(t, filepath.Join(dir, "Two", shot), strings.Repeat("x", 1024*1024))
			if packed {
				catalogfstest.Pack(t, dir)
				shot = "artwork.igdb.zip"
			}
			path := filepath.Join(dir, "Two", shot)
			old, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			mutation := func(stage string) error {
				stageDir := filepath.Join(stage, "platforms", "Console")
				if _, err := os.Lstat(filepath.Join(stageDir, "Two", shot)); !os.IsNotExist(err) {
					t.Fatal("unrelated media in stage", err)
				}
				doc := filepath.Join(stageDir, "One", "game.yaml")
				data, err := catalogfs.ReadFile(doc)
				if err != nil {
					return err
				}
				return catalogfs.WriteFile(doc, append(data, []byte("\n# isolated edit\n")...), 0644)
			}
			for _, apply := range []bool{false, true} {
				result, err := CardMutation(t.Context(), root, "Console", "web", "edit", "One", apply, true, mutation)
				if err != nil || result.Published != apply {
					t.Fatalf("mutation %+v %v", result, err)
				}
				if apply {
					undo := reverseOnce(t, root, result.ID, "undo")
					reverseOnce(t, root, undo, "redo")
				}
				now, err := os.Stat(path)
				if err != nil || !os.SameFile(old, now) || !old.ModTime().Equal(now.ModTime()) {
					t.Fatal("replaced unrelated archive", err)
				}
			}
		})
	}
}
