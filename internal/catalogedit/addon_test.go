package catalogedit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddonRawEditSafety(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "platforms", "Console")
	for name, doc := range map[string]string{
		"Voices": "schema_version: 3\naddon_for: {card: Orbit}\ntitle: Voices\neditions: {base: {releases: {jp: {}}}}\n",
		"Orbit":  "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {jp: {}}}}\n",
	} {
		if err := os.MkdirAll(filepath.Join(p, name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, name, "game.yaml"), []byte(doc), 0644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Read(root, "Console", "Voices")
	if err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{strings.Replace(c.YAML, "card: Orbit", "card: Missing", 1), strings.Replace(c.YAML, "3\naddon_for: {card: Orbit}", "2", 1)} {
		if _, err = SaveEdits(root, "Console", "Voices", c.Revision, []Edit{{Target: Target{Kind: "raw"}, YAML: &next}}); err == nil {
			t.Fatal("unsafe change accepted", next)
		}
	}
	now, err := Read(root, "Console", "Voices")
	if err != nil || now.YAML != c.YAML {
		t.Fatal(err, now)
	}
}
