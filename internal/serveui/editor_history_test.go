package serveui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/curation"
)

func historyEditorCard(t *testing.T, h http.Handler) editorCard {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/catalog/edit?platform=Console&game=One&register=1", nil))
	var card editorCard
	if err := json.Unmarshal(w.Body.Bytes(), &card); err != nil || w.Code != 200 || card.Register == nil {
		t.Fatal(err, w.Body.String())
	}
	return card
}

func TestEditorHistoryRoundTrip(t *testing.T) {
	for _, kind := range []string{"edit", "raw", "fingerprints", "disc-set", "manual"} {
		for _, packed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/packed=%v", kind, packed), func(t *testing.T) {
				root := editFixture(t)
				dir := filepath.Join(root, "platforms", "Console")
				if packed {
					catalogfstest.Pack(t, dir)
				}
				h, err := HandlerWithEditing(root, true)
				if err != nil {
					t.Fatal(err)
				}
				original := historyEditorCard(t, h)
				req := editRequest{Platform: "Console", Game: "One", Revision: original.Revision, History: true}
				want := kind
				switch kind {
				case "edit":
					req.Fields = catalogedit.Patch{"description": "saved edit"}
				case "raw", "disc-set":
					body := original.YAML + "# leave this comment intact\n"
					if kind == "disc-set" {
						body += "disc_sets:\n  Complete:\n    discs:\n      - number: 1\n        preferred: Orbit (USA)\n      - number: 2\n        card: Two\n        preferred: Orbit (Japan)\n"
					}
					req.Edits = []catalogedit.Edit{{Target: catalogedit.Target{Kind: "raw"}, YAML: &body}}
				case "fingerprints":
					req.Fields = catalogedit.Patch{"title": "Paired change"}
					req.Register = &catalogedit.DocumentEdit{Revision: original.Register.Revision, Patch: catalogedit.RegisterPatch{
						Fingerprints: []catalogedit.FingerprintEdit{{Index: -1, Fields: catalogedit.Patch{"release": "Orbit (USA)", "file": map[string]any{"name": "test.bin", "size": 16, "crc32": "aabbccdd"}}}},
					}}
				case "manual":
					registry, err := curation.Load(root)
					if err != nil {
						t.Fatal(err)
					}
					w, body := catalogCall(t, h, "/api/catalog/curation", curationRequest{Revision: registry.Revision, Name: "Personal"})
					if w.Code != 200 {
						t.Fatal(w.Body.String())
					}
					source := body["source"].(map[string]any)["id"].(string)
					req.Target = catalogedit.Target{Kind: "manual", Source: source}
					req.Fields = catalogedit.Patch{"title": "Named edit"}
					want = "edit"
				}
				preview, _ := catalogCall(t, h, "/api/catalog/edit-preview", req)
				var draft editorCard
				if err := json.Unmarshal(preview.Body.Bytes(), &draft); preview.Code != 200 || err != nil || draft.History == nil || draft.History.Published || draft.History.ID != "" || draft.History.Cost.NewBytes <= 0 || draft.History.Cost.StageBytes <= 0 {
					t.Fatal(err, preview.Body.String())
				}
				if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); !os.IsNotExist(err) {
					t.Fatal("preview created history", err)
				}
				if now := historyEditorCard(t, h); now.YAML != original.YAML || now.Register.YAML != original.Register.YAML {
					t.Fatal("preview wrote live card")
				}
				applied, _ := catalogCall(t, h, "/api/catalog/edit", req)
				var result struct {
					History catalogfold.MutationResult
					Saved   bool
					Card    editorCard
				}
				if err := json.Unmarshal(applied.Body.Bytes(), &result); err != nil || applied.Code != 200 || !result.Saved || !result.History.Published || result.History.ID == "" || result.History.Cost.NewBytes != draft.History.Cost.NewBytes {
					t.Fatal(err, applied.Body.String())
				}
				if result.Card.YAML != draft.YAML || result.Card.YAML == original.YAML {
					t.Fatal("saved game differs from preview")
				}
				if kind == "fingerprints" && (result.Card.Register == nil || result.Card.Register.YAML != draft.Register.YAML || result.Card.Register.YAML == original.Register.YAML) {
					t.Fatal("missing paired preview or save")
				}
				if stale, _ := catalogCall(t, h, "/api/catalog/edit", req); stale.Code != 409 {
					t.Fatal(stale.Body.String())
				}
				e, err := catalogfold.PreviewReverse(t.Context(), root, result.History.ID)
				if err != nil || !e.Eligible || e.Kind != want || e.Origin != "web" {
					t.Fatal(e, err)
				}
				if _, err := catalogfold.ApplyReverse(t.Context(), root, e.ID, e.Action, e.Revision, "web", false); err != nil {
					t.Fatal(err)
				}
				if restored := historyEditorCard(t, h); restored.YAML != original.YAML || restored.Register.YAML != original.Register.YAML {
					t.Fatal("restoration did not recover both original documents")
				}
			})
		}
	}
}

func TestEditorHistoryRejectsUnsafeAndBrokenDrafts(t *testing.T) {
	for _, draft := range []string{"token: never-archive-this\n", "disc_sets:\n  Invalid:\n    discs:\n      - number: 1\n        preferred: Orbit (USA)\n      - number: 2\n        card: Missing\n        preferred: Missing\n"} {
		root := editFixture(t)
		h, err := HandlerWithEditing(root, true)
		if err != nil {
			t.Fatal(err)
		}
		original := historyEditorCard(t, h)
		body := original.YAML + draft
		req := editRequest{History: true, Platform: "Console", Game: "One", Revision: original.Revision, Edits: []catalogedit.Edit{{Target: catalogedit.Target{Kind: "raw"}, YAML: &body}}}
		for _, endpoint := range []string{"/api/catalog/edit-preview", "/api/catalog/edit"} {
			w, _ := catalogCall(t, h, endpoint, req)
			if w.Code < 400 || strings.Contains(w.Body.String(), "never-archive-this") {
				t.Fatal(w.Code, w.Body.String())
			}
		}
		if now := historyEditorCard(t, h); now.YAML != original.YAML {
			t.Fatal("unsafe draft published")
		}
		if rows, err := cataloghistory.Inspect(root); err != nil || len(rows) > 0 {
			t.Fatal(rows, err)
		}
	}
}

func TestEditorHistoryOffByDefault(t *testing.T) {
	root := editFixture(t)
	h, err := HandlerWithEditing(root, true)
	if err != nil {
		t.Fatal(err)
	}
	card := historyEditorCard(t, h)
	req := editRequest{Platform: "Console", Game: "One", Revision: card.Revision, Fields: catalogedit.Patch{"description": "ordinary"}}
	for _, endpoint := range []string{"/api/catalog/edit-preview", "/api/catalog/edit"} {
		w, reply := catalogCall(t, h, endpoint, req)
		if w.Code != 200 || reply["history"] != nil {
			t.Fatal(w.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); !os.IsNotExist(err) {
		t.Fatal("ordinary edit created history", err)
	}
}

func TestEditorHistoryBrowserChoice(t *testing.T) {
	preview := strings.Index(catalogInlineJS, `const preview=await catalogPost("/api/catalog/edit-preview",payload)`)
	confirm := strings.Index(catalogInlineJS, `!catalogConfirmCardHistory(preview,folder)`)
	save := strings.Index(catalogInlineJS, `const response=await catalogPost("/api/catalog/edit",payload)`)
	if preview < 0 || confirm <= preview || save <= confirm || !strings.Contains(catalogInlineJS, `mode:true,history:false`) || !strings.Contains(catalogInlineJS, `if(f.history){`) {
		t.Fatal("history must be opt-in and show the storage estimate before saving")
	}
}
