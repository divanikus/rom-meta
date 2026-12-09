package serveui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
)

func historyGET(t *testing.T, h http.Handler, query string, code int, out any) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/catalog/history"+query, nil))
	if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

func recordedFold(t *testing.T) (string, http.Handler, string) {
	t.Helper()
	root, h := batchFoldFixture(t)
	plan := buildFoldBatch(t, h)
	w, _ := catalogCall(t, h, "/api/catalog/fold-apply", foldApplyRequest{Plan: plan.ID, History: true, Decisions: []catalogfold.Decision{{ID: 0, Revision: 1, Action: "merge"}, {ID: 1, Revision: 1, Action: "merge"}}})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var rows historyListResponse
	historyGET(t, h, "", 200, &rows)
	if len(rows.Entries) != 2 || rows.Entries[0].OperationID == "" || rows.Entries[0].OperationID != rows.Entries[1].OperationID {
		t.Fatal(rows)
	}
	historyGET(t, h, "?platform=console&card=wo", 200, &rows)
	if len(rows.Entries) != 1 || rows.Entries[0].Platform != "Console" || !rows.Entries[0].Eligible || rows.Entries[0].Origin != "web" {
		t.Fatal(rows)
	}
	return root, h, rows.Entries[0].ID
}

func historyWebPreview(t *testing.T, h http.Handler, id string) historyApplyRequest {
	t.Helper()
	w, _ := catalogCall(t, h, "/api/catalog/history-preview", historyPreviewRequest{ID: id})
	var entry catalogfold.HistoryEntry
	if err := json.Unmarshal(w.Body.Bytes(), &entry); err != nil || w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !entry.Eligible || entry.ID != id || len(entry.Files) == 0 || entry.Revision == "" {
		t.Fatal(err, w.Code, w.Body.String())
	}
	return historyApplyRequest{ID: id, Action: entry.Action, Revision: entry.Revision, Confirm: true}
}

func TestHistoryWebUndoRedo(t *testing.T) {
	root, _, id := recordedFold(t)
	// A restarted server can read the journal without the original review session.
	h, err := HandlerWithEditing(root, true)
	if err != nil {
		t.Fatal(err)
	}
	var detail catalogfold.HistoryEntry
	historyGET(t, h, "?id="+url.QueryEscape(id), 200, &detail)
	if detail.ID != id || len(detail.Files) == 0 || detail.Revision != "" || detail.Action != "undo" || detail.KeepBackup || detail.Backup != "" {
		t.Fatal(detail)
	}
	historyGET(t, h, "?id="+url.QueryEscape(id)+"&platform=Other", 400, nil)
	historyGET(t, h, "?id=..%2Fprivate", 400, nil)
	for i, action := range []string{"undo", "redo"} {
		req := historyWebPreview(t, h, id)
		if req.Action != action {
			t.Fatal(req)
		}
		rows, err := cataloghistory.Inspect(root)
		if err != nil || len(rows) != i+2 {
			t.Fatal("preview altered history", rows, err)
		}
		req.KeepBackup = i == 0
		w, _ := catalogCall(t, h, "/api/catalog/history-apply", req)
		var reply historyApplyResponse
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || w.Code != 200 || !reply.Result.Published || reply.Result.Reverses != id || reply.Result.Action != action || reply.Result.ID == "" {
			t.Fatal(err, w.Code, w.Body.String())
		}
		if w, _ = catalogCall(t, h, "/api/catalog/history-apply", req); w.Code != 409 {
			t.Fatal("replayed reversal", w.Code, w.Body.String())
		}
		id = reply.Result.ID
		var latest catalogfold.HistoryEntry
		historyGET(t, h, "?id="+url.QueryEscape(id), 200, &latest)
		if latest.Origin != "web" || latest.Kind != action || latest.KeepBackup != req.KeepBackup || (latest.Backup != "") != req.KeepBackup {
			t.Fatal(latest)
		}
		for platform, count := range map[string]int{"Console": 2 - i, "Other": 1} {
			games, err := filepath.Glob(filepath.Join(root, "platforms", platform, "*", "game.yaml"))
			if err != nil || len(games) != count {
				t.Fatal(platform, games, err)
			}
		}
	}
}

func TestHistoryWebConflictsAndConfirmation(t *testing.T) {
	root, h, id := recordedFold(t)
	req := historyWebPreview(t, h, id)
	apply := func(r historyApplyRequest, want int) {
		t.Helper()
		w, _ := catalogCall(t, h, "/api/catalog/history-apply", r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	bad := req
	bad.Confirm = false
	apply(bad, 400)
	bad = req
	bad.Revision = ""
	apply(bad, 400)
	bad = req
	bad.Action = "force"
	apply(bad, 400)
	bad = req
	bad.Revision = "stale"
	apply(bad, 409)
	bad = req
	bad.Action = "redo"
	apply(bad, 409)
	release, err := catalogedit.Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	historyGET(t, h, "", 200, nil)
	apply(req, 409)
	release()
	games, err := filepath.Glob(filepath.Join(root, "platforms", "Console", "*", "game.yaml"))
	if err != nil || len(games) != 1 {
		t.Fatal(games, err)
	}
	const manual = "title: Manual change\n"
	if err := os.WriteFile(games[0], []byte(manual), 0644); err != nil {
		t.Fatal(err)
	}
	apply(req, 409)
	if data, err := os.ReadFile(games[0]); err != nil || string(data) != manual {
		t.Fatal(err, string(data))
	}
	var detail catalogfold.HistoryEntry
	historyGET(t, h, "?id="+url.QueryEscape(id), 200, &detail)
	if detail.Eligible || !strings.Contains(detail.Hold, "game.yaml") {
		t.Fatal(detail)
	}
	rows, err := cataloghistory.Inspect(root)
	if err != nil || len(rows) != 2 {
		t.Fatal("blocked writes changed history", rows, err)
	}
}

func TestHistoryWebAccess(t *testing.T) {
	root := t.TempDir()
	read, err := Handler(root)
	if err != nil {
		t.Fatal(err)
	}
	edit, err := HandlerWithEditing(root, true)
	if err != nil {
		t.Fatal(err)
	}
	historyGET(t, read, "", 403, nil)
	historyGET(t, read, "?id=example", 403, nil)
	historyGET(t, edit, "", 200, nil)
	for _, path := range []string{"/api/catalog/history-preview", "/api/catalog/history-apply"} {
		if w, _ := catalogCall(t, read, path, map[string]string{"id": "example"}); w.Code != 403 {
			t.Fatal(w.Code)
		}
		for _, tc := range []struct {
			method, origin, kind string
			want                 int
		}{{"GET", "", "", 405}, {"POST", "https://invalid.example", "application/json", 403}, {"POST", "", "text/plain", 415}, {"POST", "", "application/json", 400}} {
			r := httptest.NewRequest(tc.method, path, strings.NewReader(`{"force":true}`))
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Content-Type", tc.kind)
			w := httptest.NewRecorder()
			edit.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatal(path, tc, w.Code)
			}
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	for _, marker := range []string{"data-settings-section=\"history\"", "/api/catalog/history-preview", "/api/catalog/history-apply", "history-confirm", "confirm:true", "result?.published", "history-keep", "history-filters"} {
		if !strings.Contains(libraryJS, marker) {
			t.Error("missing browser control", marker)
		}
	}
}
