package catalogfold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
)

func writeAddon(t *testing.T, dir, parent string) {
	t.Helper()
	writeFoldFile(t, filepath.Join(dir, "Voices", "game.yaml"), fmt.Sprintf("schema_version: 3\ntitle: Voices\naddon_for: {card: %q} # retain\neditions: {base: {releases: {v1: {}, v2: {}, v3: {}}}}\n", parent))
	writeFoldFile(t, filepath.Join(dir, "Voices", "fingerprints.yaml"), "schema_version: 2\nitems: [{edition: base, release: v1, file: {name: voice.iso}}]\n")
}

func TestAddonNativeRename(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint(packed), func(t *testing.T) {
			root, dir := nativeFixture(t, false)
			writeAddon(t, dir, "One")
			if packed {
				catalogfstest.Pack(t, dir)
			}
			check := func(want string) {
				t.Helper()
				cards, err := cm.ReadNativePlatform(dir)
				if err != nil || len(cm.UnresolvedAddons(cards)) > 0 {
					t.Fatal(err)
				}
				for _, card := range cards {
					if card.Folder == "Voices" {
						g, _ := card.OriginalDocuments()
						if card.Game.AddonFor.Card != want || len(card.Fingerprints.Items) != 1 || !strings.Contains(string(g), "# retain") {
							t.Fatal(string(g))
						}
						return
					}
				}
				t.Fatal("missing add-on")
			}
			move := func(stage string) error {
				base := filepath.Join(stage, "platforms", "Console")
				return os.Rename(filepath.Join(base, "One"), filepath.Join(base, "Renamed"))
			}
			if _, err := NativeMutation(t.Context(), root, "Console", "web", "edit", false, true, move); err != nil {
				t.Fatal(err)
			}
			check("One")
			done, err := NativeMutation(t.Context(), root, "Console", "web", "edit", true, true, move)
			if err != nil || !done.Published {
				t.Fatal(done, err)
			}
			check("Renamed")
			undo := reverseNative(t, root, done.ID)
			check("One")
			reverseNative(t, root, undo)
			check("Renamed")
		})
	}
}

func TestAddonBlocksLossAndMissingTargets(t *testing.T) {
	root, dir := nativeFixture(t, false)
	writeAddon(t, dir, "One")
	before := migrationDigest(t, dir)
	for _, mode := range []string{"lost", "declassify", "classify", "ambiguous"} {
		_, err := NativeMutation(t.Context(), root, "Console", "web", "edit", true, true, func(stage string) error {
			base := filepath.Join(stage, "platforms", "Console")
			switch mode {
			case "lost":
				return os.RemoveAll(filepath.Join(base, "One"))
			case "classify":
				path := filepath.Join(base, "Two", "game.yaml")
				raw := strings.Replace(readFoldFile(t, path), "schema_version: 2", "schema_version: 3\naddon_for: {card: One}", 1)
				return os.WriteFile(path, []byte(raw), 0644)
			case "declassify":
				return catalogfs.WriteFile(filepath.Join(base, "Voices", "game.yaml"), []byte("schema_version: 2\ntitle: Voices\neditions: {base: {releases: {v1: {}, v2: {}, v3: {}}}}\n"), 0644)
			default:
				if e := os.Rename(filepath.Join(base, "One"), filepath.Join(base, "Renamed")); e != nil {
					return e
				}
				path := filepath.Join(base, "Renamed", "game.yaml")
				return os.WriteFile(path, []byte(strings.Replace(readFoldFile(t, path), "title: Orbit", "title: Different", 1)), 0644)
			}
		})
		if err == nil || !strings.Contains(err.Error(), "addon_for") || migrationDigest(t, dir) != before {
			t.Fatal(mode, err)
		}
	}
	writeAddon(t, dir, "Missing")
	p, err := Migrate(t.Context(), root, "Console", MigrationOptions{})
	if err != nil || len(p.Holds) != 1 || !strings.Contains(p.Holds[0], "addon_for") || p.Noop {
		t.Fatal(p, err)
	}
	done, err := NativeMutation(t.Context(), root, "Console", "web", "edit", true, true, func(stage string) error {
		path := filepath.Join(stage, "platforms", "Console", "Voices", "game.yaml")
		return os.WriteFile(path, []byte(strings.Replace(readFoldFile(t, path), "title: Voices", "title: Revised", 1)), 0644)
	})
	if err != nil || !done.Published {
		t.Fatal(done, err)
	}
	reverseNative(t, root, done.ID)
}

func TestAddonFoldAndSplitGuard(t *testing.T) {
	root, dir := nativeFixture(t, false)
	opts := Options{DataRoot: root, Platform: "Console", History: true}
	initial, err := Fold(opts)
	if err != nil || len(initial.Groups) != 1 {
		t.Fatal(initial, err)
	}
	writeAddon(t, dir, initial.Groups[0].Merge[0].Folder)
	blocked, err := Fold(opts)
	if err != nil || len(blocked.Groups) != 1 || !strings.Contains(blocked.Groups[0].HoldReason, "addon_for") {
		t.Fatal(blocked, err)
	}
	path := filepath.Join(dir, "Voices")
	game, fp, err := catalogfs.ReadCardDocuments(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := renderNativeSplit(game, fp, SplitGroup{Folder: "Voices"}, SplitOptions{}); err == nil || !strings.Contains(err.Error(), "addon_for") {
		t.Fatal(err)
	}
	first := catalogGame{Folder: "Voices", Path: path}
	second := catalogGame{Folder: "One", Path: filepath.Join(dir, "One")}
	if _, _, err := mergeNative([]catalogGame{first, second}, Group{}); err == nil || !strings.Contains(err.Error(), "addon_for") {
		t.Fatal(err)
	}
}
