package catalogfold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
)

func TestSchemaGuardChecksOnlyChangedOwners(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := t.TempDir()
		platform := filepath.Join(root, "platforms", "Console")
		for _, name := range []string{"One", "Two"} {
			writeFoldGame(t, root, "Console", name, name, "Example", "111")
		}
		newer := filepath.Join(platform, "Owner")
		writeFoldFile(t, filepath.Join(newer, "game.yaml"), "schema_version: 28\ntitle: Newer\n")
		if packed {
			catalogfstest.Pack(t, platform)
		}
		physical := "game.yaml"
		if packed {
			physical = "metadata.zip"
		}
		before := readFoldFile(t, filepath.Join(newer, physical))
		tx, err := beginPlatformTransaction(root, "Console")
		if err != nil {
			t.Fatal(err)
		}
		defer tx.abort()
		if err = os.RemoveAll(filepath.Join(tx.stagePath, "Owner")); err != nil {
			t.Fatal(err)
		}
		if err = tx.commit(false); err == nil || !strings.Contains(err.Error(), "schema_version") || tx.published {
			t.Fatal(tx.published, err)
		}
		if readFoldFile(t, filepath.Join(newer, physical)) != before {
			t.Fatal("removed newer card")
		}
		other, err := beginPlatformTransaction(root, "Console")
		if err != nil {
			t.Fatal(err)
		}
		defer other.abort()
		writeFoldFile(t, filepath.Join(other.stagePath, "One", "notes.txt"), "note")
		if err = other.commit(false); err != nil || !other.published {
			t.Fatal(other.published, err)
		}
		if readFoldFile(t, filepath.Join(newer, physical)) != before {
			t.Fatal("changed unrelated newer card")
		}
	}
}
