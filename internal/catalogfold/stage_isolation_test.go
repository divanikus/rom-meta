package catalogfold

import (
	"os"
	"path/filepath"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
)

func TestFoldStagePackedMetadataAndMediaIsolation(t *testing.T) {
	root := t.TempDir()
	live := filepath.Join(root, "platforms", "Console", "Game")
	writeFoldFile(t, filepath.Join(live, "game.yaml"), "title: Original\n")
	writeFoldFile(t, filepath.Join(live, "fingerprints.yaml"), "items: []\n")
	cover := filepath.Join("media", "box-front.launchbox.jpg")
	writeFoldFile(t, filepath.Join(live, cover), "original artwork")
	catalogfstest.Pack(t, filepath.Dir(live))

	const metadata = "metadata.zip"
	const artwork = "artwork.launchbox.zip"
	if err := os.Chmod(filepath.Join(live, metadata), 0o660); err != nil {
		t.Fatal(err)
	}
	metadataBefore := readFoldFile(t, filepath.Join(live, metadata))
	artworkBefore := readFoldFile(t, filepath.Join(live, artwork))
	tx, err := beginPlatformTransaction(root, "Console")
	if err != nil {
		t.Fatal(err)
	}
	defer tx.abort()
	staged := filepath.Join(tx.stagePath, "Game")
	shared := func(name string) bool {
		t.Helper()
		a, err := os.Stat(filepath.Join(live, name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(filepath.Join(staged, name))
		if err != nil {
			t.Fatal(err)
		}
		if name == metadata && (a.Mode().Perm() != b.Mode().Perm() || !a.ModTime().Equal(b.ModTime())) {
			t.Fatalf("metadata attributes changed during staging: live=%v stage=%v", a, b)
		}
		return os.SameFile(a, b)
	}
	if shared(metadata) {
		t.Fatal("mutable metadata archive shares the live inode")
	}
	// Check the optimization only on filesystems that actually support links.
	if err := os.Link(filepath.Join(live, artwork), filepath.Join(root, "probe")); err == nil && !shared(artwork) {
		t.Fatal("stage unnecessarily copied unchanged artwork")
	}
	if err := catalogfs.WriteFile(filepath.Join(staged, cover), []byte("replacement artwork"), 0o644); err != nil {
		t.Fatal(err)
	}
	if shared(artwork) {
		t.Fatal("packed media change reused the live archive")
	}
	if data, err := catalogfs.ReadFile(filepath.Join(staged, cover)); err != nil || string(data) != "replacement artwork" {
		t.Fatalf("staged artwork = %q, %v", data, err)
	}
	// Exercise a raw overwrite too, independent of catalogfs ZIP replacement.
	writeFoldFile(t, filepath.Join(staged, metadata), "staged only")
	tx.abort()
	if readFoldFile(t, filepath.Join(live, metadata)) != metadataBefore ||
		readFoldFile(t, filepath.Join(live, artwork)) != artworkBefore {
		t.Fatal("aborted staged writes changed a live archive")
	}
}

func TestFoldStageIsolatesMutableNamesIgnoringCase(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "live"), filepath.Join(root, "stage")
	names := []string{"GAME.YAML", "Fingerprints.YAML", "Metadata.zip", "_INDEX.sqlite"}
	for _, name := range names {
		writeFoldFile(t, filepath.Join(source, name), "live")
	}
	if err := clonePlatformForFoldContext(t.Context(), source, target); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		writeFoldFile(t, filepath.Join(target, name), "staged")
		if readFoldFile(t, filepath.Join(source, name)) != "live" {
			t.Errorf("staged write changed live %s", name)
		}
	}
}

func TestFoldStageRejectsNonDirectoryAndSymlink(t *testing.T) {
	root := t.TempDir()
	external := filepath.Join(root, "external")
	writeFoldFile(t, external, "untouched")
	if err := clonePlatformForFoldContext(t.Context(), external, filepath.Join(root, "bad")); err == nil {
		t.Fatal("accepted a file in place of a platform")
	}
	source := filepath.Join(root, "platforms", "Console")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(source, "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := clonePlatformForFoldContext(t.Context(), source, filepath.Join(root, "stage")); err == nil {
		t.Fatal("staged a symlink outside the platform")
	}
}
