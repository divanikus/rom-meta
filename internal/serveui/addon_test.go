package serveui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfstest"
)

func TestAddonInventoryAndEditor(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := t.TempDir()
		dir := filepath.Join(root, "platforms", "Console", "One")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		const g = `schema_version: 3
title: Orbit Voices
addon_for: {card: Orbit}
editions:
  base:
    default_release: one
    releases: {one: {}, two: {}, three: {}}
`
		if err := os.WriteFile(filepath.Join(dir, "game.yaml"), []byte(g), 0644); err != nil {
			t.Fatal(err)
		}
		if packed {
			catalogfstest.Pack(t, filepath.Dir(dir))
		}
		h, err := HandlerWithEditing(root, true)
		if err != nil {
			t.Fatal(err)
		}
		var detail gameResponse
		requestJSON(t, h, "/api/game?platform=Console&game=One", &detail)
		if detail.Game.AddonFor != "Orbit" || len(detail.Game.Releases) != 3 || detail.Game.DefaultRelease != "one" {
			t.Fatal(detail.Game)
		}
		item, err := readGameListItem(root, "Console", "One")
		if err != nil || item.AddonFor != "Orbit" {
			t.Fatal(err, item)
		}
		for _, target := range []string{"es-de", "launchbox"} {
			preview := postPreview(t, h, exportPreviewRequest{Platform: "Console", Settings: exportSettings{Target: target, Language: "en", Media: "none"}, Games: []previewGameRequest{{Folder: "One", Edition: "base", Release: "two"}}, IncludeRaw: true})
			if len(preview.Games) != 1 {
				t.Fatal(preview)
			}
			row := preview.Games[0]
			if row.Error != "" || row.Preview == nil || row.Preview.AddonFor != "Orbit" || row.Preview.Release != "two" || row.Raw != nil || !strings.Contains(strings.Join(row.Preview.Warnings, " "), "Inventory only") {
				t.Fatalf("%+v", row)
			}
		}
		original := historyEditorCard(t, h)
		req := editRequest{Platform: "Console", Game: "One", Revision: original.Revision, History: true, Target: catalogedit.Target{Kind: "metadata", Edition: "base", Release: "two"}, Fields: catalogedit.Patch{"publisher": "Edited"}}
		saved, _ := catalogCall(t, h, "/api/catalog/edit", req)
		var result struct{ History catalogfold.MutationResult }
		if json.Unmarshal(saved.Body.Bytes(), &result) != nil || saved.Code != 200 {
			t.Fatal(saved.Code, saved.Body.String())
		}
		if now := historyEditorCard(t, h); !strings.Contains(now.YAML, "addon_for") || !strings.Contains(now.YAML, "schema_version: 3") || !strings.Contains(now.YAML, "Edited") {
			t.Fatal(now.YAML)
		}
		reverse, err := catalogfold.PreviewReverse(t.Context(), root, result.History.ID)
		if err != nil || !reverse.Eligible {
			t.Fatal(err, reverse)
		}
		if _, err = catalogfold.ApplyReverse(t.Context(), root, reverse.ID, reverse.Action, reverse.Revision, "web", false); err != nil {
			t.Fatal(err)
		}
		if now := historyEditorCard(t, h); now.YAML != original.YAML {
			t.Fatal("original add-on not restored", now.YAML)
		}
	}
}
