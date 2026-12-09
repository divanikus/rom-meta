package catalog

import (
	"path/filepath"
	"testing"

	"rommeta/internal/catalogfstest"
)

func TestNativeValidation(t *testing.T) {
	for _, packed := range []bool{false, true} {
		for _, bad := range []bool{false, true} {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console", "Orbit")
			writeFile(t, filepath.Join(dir, "game.yaml"), "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {usa: {legacy_keys: [first]}}}, plus: {releases: {usa: {}}}}\n")
			ed := "plus"
			if bad {
				ed = "missing"
			}
			writeFile(t, filepath.Join(dir, "fingerprints.yaml"), "items: [{edition: "+ed+", release: usa, file: {name: x.bin}}]\n")
			writeFile(t, filepath.Join(dir, "media", "first", "box-front.openvgdb.png"), "image")
			writeFile(t, filepath.Join(root, "source-policies.yaml"), "sources: {openvgdb: {media: {redistributable: false}}}\n")
			if packed {
				catalogfstest.Pack(t, filepath.Dir(dir))
			}
			issues, err := Validate(root)
			if err != nil || (len(issues) > 0) != bad {
				t.Fatalf("packed %t invalid %t: %v %v", packed, bad, issues, err)
			}
		}
	}
}
