package catalogedit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
)

func TestSchemaPreventsImplicitEditorDowngrade(t *testing.T) {
	for _, packed := range []bool{false, true} {
		for _, name := range []string{"game.yaml", "fingerprints.yaml"} {
			root, dir, _, _ := registerFixture(t, false)
			file := filepath.Join(dir, name)
			original, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(file, append([]byte("schema_version: 2\n"), original...), 0644); err != nil {
				t.Fatal(err)
			}
			if packed {
				catalogfstest.Pack(t, filepath.Dir(dir))
			}
			read := func(name string) []byte {
				data, err := catalogfs.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			game, fp := read("game.yaml"), read("fingerprints.yaml")
			v1 := strings.Replace(registerGame, "title: Orbit", "title: Overwrite", 1)
			raw := []Edit{{Target: Target{Kind: "raw"}, YAML: &v1}}
			check := func(err error) {
				if err == nil || !strings.Contains(err.Error(), "schema_version") {
					t.Fatal(name, packed, err)
				}
				if Hash(game) != Hash(read("game.yaml")) || Hash(fp) != Hash(read("fingerprints.yaml")) {
					t.Fatal("modified incompatible card")
				}
			}
			_, err = Save(root, "Console", "Orbit", Hash(game), Patch{"title": "Overwrite"})
			check(err)
			_, err = SaveEdits(root, "Console", "Orbit", Hash(game), raw)
			check(err)
			_, err = SaveDocuments(root, "Console", "Orbit", Hash(game), raw, DocumentEdit{Revision: Hash(fp)})
			check(err)
		}
	}
	root, _, card, reg := registerFixture(t, false)
	draft := "schema_version: 8\n" + registerFP
	if _, err := SaveDocuments(root, "Console", "Orbit", card.Revision, nil, DocumentEdit{Revision: reg.Revision, YAML: &draft}); err == nil || !strings.Contains(err.Error(), "schema_version") {
		t.Fatal(err)
	}
}
