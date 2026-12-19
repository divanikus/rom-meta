package serveui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfstest"
)

func TestTabPreviewChecksOnlyTheCurrentPair(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := t.TempDir()
		dir := filepath.Join(root, "platforms", "Console")
		writeTestFile(t, filepath.Join(dir, "One", "game.yaml"), "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {retail: {}}}}\n")
		writeTestFile(t, filepath.Join(dir, "One", "fingerprints.yaml"), "schema_version: 2\nitems: [{edition: base, release: retail, file: {name: Orbit.bin}}]\n")
		// An unrelated unreadable document reveals any platform-wide scan.
		writeTestFile(t, filepath.Join(dir, "Other", "game.yaml"), "schema_version: 2\ntitle: [\n")
		if packed {
			catalogfstest.Pack(t, dir)
		}
		h, err := HandlerWithEditing(root, true)
		if err != nil {
			t.Fatal(err)
		}
		before := historyEditorCard(t, h)
		req := editRequest{Platform: "Console", Game: "One", Revision: before.Revision,
			Target: catalogedit.Target{Kind: "library", Match: -1}, Fields: catalogedit.Patch{"title": "Draft"},
			Register: &catalogedit.DocumentEdit{Revision: before.Register.Revision}}
		const tab = "/api/catalog/edit-preview?scope=card"
		if w, _ := catalogCall(t, h, tab, req); w.Code != 200 || !strings.Contains(w.Body.String(), "Draft") {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, path := range []string{"/api/catalog/edit-preview", "/api/catalog/edit?scope=card"} {
			if w, _ := catalogCall(t, h, path, req); w.Code < 400 {
				t.Fatal("skipped full checks", path)
			}
		}
		req.History = true
		if w, _ := catalogCall(t, h, tab, req); w.Code < 400 {
			t.Fatal("skipped history checks")
		}
		req.History = false
		req.Register.Revision = "stale"
		if w, _ := catalogCall(t, h, tab, req); w.Code < 400 {
			t.Fatal("accepted stale register")
		}
		req.Register.Revision = before.Register.Revision
		broken := "schema_version: 2\nitems: [{edition: base, release: missing, file: {name: Orbit.bin}}]\n"
		req.Register.YAML = &broken
		if w, _ := catalogCall(t, h, tab, req); w.Code < 400 {
			t.Fatal("accepted dangling local owner")
		}
		if after := historyEditorCard(t, h); after.YAML != before.YAML || after.Register.YAML != before.Register.YAML {
			t.Fatal("tab switch or rejected save wrote data")
		}
	}
}

func TestNativeEditorBrowser(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := t.TempDir()
		dir := filepath.Join(root, "platforms", "Console", "One")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string]string{
			"game.yaml":         "schema_version: 2\ntitle: Orbit\ndefault_edition: plus\neditions: {base: {releases: {usa: {}}}, plus: {releases: {usa: {}}}}\n",
			"fingerprints.yaml": "items: [{edition: plus, release: usa, file: {name: hint.sfc}}]\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if packed {
			catalogfstest.Pack(t, filepath.Dir(dir))
		}
		h, err := HandlerWithEditing(root, true)
		if err != nil {
			t.Fatal(err)
		}
		original := historyEditorCard(t, h)
		if original.SchemaVersion != 2 || original.Register.DefaultEdition != "plus" || len(original.Register.Releases) != 2 {
			t.Fatalf("%+v", original)
		}
		for query, want := range map[string]int{"&release=usa": 400, "&edition=plus&release=usa": 200, "&edition=base&release=usa": 200} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/api/fingerprints?platform=Console&game=One"+query, nil))
			if w.Code != want {
				t.Fatal(w.Code, w.Body.String())
			}
			if strings.Contains(query, "edition=plus") != strings.Contains(w.Body.String(), `"filename_hint"`) {
				t.Fatal(w.Body.String())
			}
		}
		req := editRequest{Platform: "Console", Game: "One", Revision: original.Revision, History: true,
			Target: catalogedit.Target{Kind: "metadata", Edition: "plus", Release: "usa"}, Fields: catalogedit.Patch{"publisher": "Edited"},
			Register: &catalogedit.DocumentEdit{Revision: original.Register.Revision, Patch: catalogedit.RegisterPatch{
				Fingerprints: []catalogedit.FingerprintEdit{{Index: 0, Fields: catalogedit.Patch{"file": map[string]any{"name": "new.sfc"}}}},
			}},
		}
		preview, _ := catalogCall(t, h, "/api/catalog/edit-preview", req)
		if preview.Code != 200 || !strings.Contains(preview.Body.String(), "new.sfc") {
			t.Fatal(preview.Body.String())
		}
		if now := historyEditorCard(t, h); now.YAML != original.YAML || now.Register.YAML != original.Register.YAML {
			t.Fatal("preview published documents")
		}
		saved, _ := catalogCall(t, h, "/api/catalog/edit", req)
		var result struct {
			History catalogfold.MutationResult
			Card    editorCard
		}
		if err := json.Unmarshal(saved.Body.Bytes(), &result); err != nil || saved.Code != 200 || !result.History.Published || !strings.Contains(result.Card.YAML, "Edited") {
			t.Fatal(err, saved.Body.String())
		}
		e, err := catalogfold.PreviewReverse(t.Context(), root, result.History.ID)
		if err != nil || !e.Eligible {
			t.Fatal(err, e)
		}
		if _, err := catalogfold.ApplyReverse(t.Context(), root, e.ID, e.Action, e.Revision, "web", false); err != nil {
			t.Fatal(err)
		}
		if now := historyEditorCard(t, h); now.YAML != original.YAML || now.Register.YAML != original.Register.YAML {
			t.Fatal("undo failed")
		}
	}
}

func TestNativeStructureWebRoundTrip(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := t.TempDir()
		dir := filepath.Join(root, "platforms", "Console", "One")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(dir, "game.yaml"), `schema_version: 2
title: Orbit
default_edition: base
editions:
  base:
    default_release: usa
    releases:
      usa: {}
      eu: {}
      set:
        disc_set:
          custom: keep
          discs:
            - number: 1
              disc: main
              extension: "007" # owner note
            - number: 2
              disc: bonus
discs: {main: {}, bonus: {title: Demo}}
`)
		writeTestFile(t, filepath.Join(dir, "fingerprints.yaml"), "schema_version: 2\nitems: [{edition: base, release: usa, file: {name: Orbit.rom}}]\n")
		if packed {
			catalogfstest.Pack(t, filepath.Dir(dir))
		}
		h, err := HandlerWithEditing(root, true)
		if err != nil {
			t.Fatal(err)
		}
		before := historyEditorCard(t, h)
		if before.Register.DiscTitles["bonus"] != "Demo" {
			t.Fatal(before.Register)
		}
		title, main := "Special", "Main program"
		slots := []any{map[string]any{"number": 0, "disc": "bonus", "optional": true, "alternatives": []string{"2"}}, map[string]any{"number": 1, "disc": "main"}}
		set := map[string]any{"boot": 1, "discs": slots}
		req := editRequest{Platform: "Console", Game: "One", Revision: before.Revision, History: true, Register: &catalogedit.DocumentEdit{Revision: before.Register.Revision, Patch: catalogedit.RegisterPatch{
			Editions:        []catalogedit.EditionEdit{{Name: "plus", Title: &title}},
			DefaultReleases: map[string]string{"base": "eu", "plus": "usa"},
			Discs:           []catalogedit.DiscEdit{{Name: "2"}, {Original: "main", Name: "main", Title: &main}},
			Releases: []catalogedit.ReleaseEdit{
				{OriginalEdition: "base", Original: "usa", Edition: "plus", Name: "usa"},
				{Edition: "base", Original: "set", Name: "set", SlotOrigins: []int{1, 0}, Fields: catalogedit.Patch{"disc_set": set}},
			},
			Fingerprints: []catalogedit.FingerprintEdit{{Index: 0, Fields: catalogedit.Patch{"edition": "plus"}}, {Index: -1, Fields: catalogedit.Patch{"disc": "2", "file": map[string]any{"name": "bonus.chd"}}}},
		}}}
		for _, bad := range []func() func(){
			func() func() { set["boot"] = 0; return func() { set["boot"] = 1 } },
			func() func() {
				s := slots[1].(map[string]any)
				s["card"] = "Missing"
				return func() { delete(s, "card") }
			},
			func() func() { o := req.Register.Patch.Releases[1].SlotOrigins; o[1] = 1; return func() { o[1] = 0 } },
		} {
			restore := bad()
			if w, _ := catalogCall(t, h, "/api/catalog/edit", req); w.Code < 400 {
				t.Fatal("accepted invalid set", w.Body.String())
			}
			restore()
		}
		w, _ := catalogCall(t, h, "/api/catalog/edit-preview", req)
		var draft editorCard
		if err := json.Unmarshal(w.Body.Bytes(), &draft); err != nil || w.Code != 200 || draft.Register == nil {
			t.Fatal(err, w.Body.String())
		}
		if draft.Register.EditionTitles["plus"] != title || draft.Register.DiscTitles["main"] != main || !strings.Contains(draft.YAML, "owner note") || !strings.Contains(draft.YAML, `"007"`) || !strings.Contains(draft.YAML, "custom: keep") || draft.Register.Fingerprints[0].Fields["edition"] != "plus" {
			t.Fatal(draft.YAML, draft.Register)
		}
		if now := historyEditorCard(t, h); now.YAML != before.YAML || now.Register.YAML != before.Register.YAML {
			t.Fatal("preview or failed edit changed card")
		}
		w, _ = catalogCall(t, h, "/api/catalog/edit", req)
		var result struct {
			History catalogfold.MutationResult
			Card    editorCard
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || !result.History.Published || result.Card.YAML != draft.YAML || result.Card.Register.YAML != draft.Register.YAML {
			t.Fatal(err, w.Body.String())
		}
		if w, _ := catalogCall(t, h, "/api/catalog/edit", req); w.Code != 409 {
			t.Fatal("stale draft accepted")
		}
		id := result.History.ID
		for _, want := range []editorCard{before, draft} {
			p, err := catalogfold.PreviewReverse(t.Context(), root, id)
			if err != nil || !p.Eligible {
				t.Fatal(err, p)
			}
			r, err := catalogfold.ApplyReverse(t.Context(), root, p.ID, p.Action, p.Revision, "web", false)
			if err != nil || !r.Published {
				t.Fatal(err, r)
			}
			id = r.ID
			if now := historyEditorCard(t, h); now.YAML != want.YAML || now.Register.YAML != want.Register.YAML {
				t.Fatal("wrong documents after reversal")
			}
		}
	}
}
