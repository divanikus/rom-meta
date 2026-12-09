package catalogtxn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func metadataPut(t *testing.T, root, rel, body string) string {
	t.Helper()
	name := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return name
}

func metadataScan(t *testing.T, root string) Tree {
	t.Helper()
	tree, err := InspectMetadata(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestMetadataInventory(t *testing.T) {
	root := t.TempDir()
	docs := []string{"_catalog.yaml", "_platform.yaml", "catalog-storage.yaml", "!A/game.yaml", "A/game.yaml", "A/fingerprints.yaml", "A B/metadata.zip", "_Orbit/game.yaml"}
	want := append(slices.Clone(docs), "!A", "A", "A B", "_Orbit")
	slices.Sort(want)
	for _, p := range docs {
		metadataPut(t, root, p, "v1")
	}
	before := metadataScan(t, root)
	all, err := InspectPayload(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !before.IsMetadata() || all.IsMetadata() || all.MetadataPaths() != nil || all.Revision != before.Revision || all.ContentDigest() != before.ContentDigest() {
		t.Fatal("metadata-only tree disagrees with full inventory")
	}
	if got := before.MetadataPaths(); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if dir, ok := before.Lookup("."); !ok || !dir.Mode.IsDir() {
		t.Fatal("missing root")
	}
	for _, p := range []string{"_index.sqlite", "_catalog-revision", "_service/foo.yaml", ".old/game.yaml", "A/media/deep/game.yaml", "A/media/metadata.zip", "A/artwork.misc.zip", "A/custom.yaml", "A/notes.txt", "opaque.txt"} {
		metadataPut(t, root, p, "sidecar")
	}
	edited := metadataScan(t, root)
	if edited.Revision != before.Revision || edited.ContentDigest() != before.ContentDigest() || edited.Bytes() != int64(2*len(docs)) || len(before.Diff(edited)) != 0 {
		t.Fatal("unrelated payload affected metadata identity")
	}
	path := filepath.Join(root, "A", "game.yaml")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	metadataPut(t, root, "A/game.yaml", "v2")
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	now := metadataScan(t, root)
	if edited.Revision == now.Revision || edited.ContentDigest() == now.ContentDigest() {
		t.Fatal("missed same-stat edit")
	}
}

func TestMetadataRecoveryEndpoints(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"_platform.yaml", "_catalog.yaml", "A/game.yaml", "B/metadata.zip"} {
		metadataPut(t, root, p, "v1")
	}
	before := metadataScan(t, root)
	metadataPut(t, root, "A/game.yaml", "v2")
	mixed := metadataScan(t, root)
	metadataPut(t, root, "_platform.yaml", "v2")
	after := metadataScan(t, root)
	changes := before.Diff(after)
	if len(changes) != 2 {
		t.Fatal(changes)
	}
	for _, src := range []Tree{before, mixed, after} {
		for next, want := range map[bool]Tree{false: before, true: after} {
			got, err := src.WithMetadataStates(changes, next)
			if err != nil || got.Revision != want.Revision || got.ContentDigest() != want.ContentDigest() || !got.IsMetadata() {
				t.Fatal(next, err)
			}
		}
	}
	if len(before.Diff(mixed)) != 1 || len(mixed.Diff(after)) != 1 {
		t.Fatal("input inventory mutated")
	}
	metadataPut(t, root, "B/metadata.zip", "external")
	other, err := metadataScan(t, root).WithMetadataStates(changes, true)
	if err != nil || other.ContentDigest() == after.ContentDigest() {
		t.Fatal("lost unrelated metadata edit", err)
	}
	metadataPut(t, root, "A/game.yaml", "external")
	if _, err := metadataScan(t, root).WithMetadataStates(changes, true); err == nil {
		t.Fatal("overwriting third state")
	}
	bad := changes[0]
	bad.After = &State{SHA256: "no"}
	for _, c := range [][]Change{{bad}, {changes[0], changes[0]}, {{Path: "_platform.yaml", Before: changes[1].Before}}, {{Path: "A", Before: changes[0].Before, After: changes[0].After}}, {{Path: "A/other.yaml", Before: changes[0].Before, After: changes[0].After}}} {
		if _, err := mixed.WithMetadataStates(c, false); err == nil {
			t.Fatal("accepted invalid replacement", c)
		}
	}
	if _, err := Absent().WithMetadataStates(changes, true); err == nil {
		t.Fatal("missing scope")
	}
}

func TestMetadataRejectsUnsafeInput(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := InspectMetadata(ctx, root); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, n := range []string{"game/GAME.YAML", "_CATALOG.yaml", "catalog-conversion.pending"} {
		dir := t.TempDir()
		metadataPut(t, dir, n, "alias")
		if _, err := InspectMetadata(t.Context(), dir); err == nil {
			t.Fatal("unsafe name", n)
		}
	}
	for _, n := range []string{"_platform.yaml", "game/game.yaml", "game/metadata.zip"} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, n), 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := InspectMetadata(t.Context(), dir); err == nil {
			t.Fatal("accepted directory as document", n)
		}
	}
}

func TestMetadataLinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	file := metadataPut(t, outside, "game.yaml", "unrelated")
	metadataPut(t, root, "Orbit/game.yaml", "original")
	before := metadataScan(t, root)
	if err := os.Symlink(outside, filepath.Join(root, "Orbit", "media")); err != nil {
		t.Skip(err)
	}
	if metadataScan(t, root).Revision != before.Revision {
		t.Fatal("traversed media link")
	}
	for _, p := range []struct{ source, dest string }{{outside, "Card"}, {file, "_catalog.yaml"}, {file, "Orbit/fingerprints.yaml"}} {
		link := filepath.Join(root, p.dest)
		if err := os.Symlink(p.source, link); err != nil {
			t.Fatal(err)
		}
		if _, err := InspectMetadata(t.Context(), root); err == nil {
			t.Fatal("followed link", p.dest)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
}
