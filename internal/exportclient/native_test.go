package exportclient

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"testing"
)

func TestRemoteNativeEditionParity(t *testing.T) {
	root, roms := t.TempDir(), t.TempDir()
	data := []byte("test payload")
	card(t, root, "n64", "Example", "Game", "plus", "Known.z64", data)
	dir := filepath.Join(root, "platforms", "n64", "Example")
	put(t, filepath.Join(dir, "game.yaml"), []byte("schema_version: 2\ntitle: Game\neditions:\n  original: {releases: {usa: {}}}\n  plus: {title: Ultimate Game, releases: {usa: {regions: [USA]}}}\n"))
	put(t, filepath.Join(dir, "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems:\n - edition: plus\n   release: usa\n   file: {name: Known.z64, size: %d, sha1: \"%x\"}\n - edition: original\n   release: usa\n   file: {name: Hint.z64}\n", len(data), sha1.Sum(data))))
	put(t, filepath.Join(roms, "Known.z64"), data)
	put(t, filepath.Join(roms, "Hint.z64"), []byte("unknown"))
	srv := server(t, root, nil)
	defer srv.Close()
	assertLocalParity(t, root, roms, "n64", srv.URL)
}
