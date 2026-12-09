package serveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
)

func TestDATRecordedBrowserPlanAndApply(t *testing.T) {
	s, _ := importTestServer(t)
	w, job := uploadTestDAT(t, s, "sample.dat", []byte(webTestDAT))
	if w.Code != 202 {
		t.Fatal(w.Body.String())
	}
	checkReady := func() libraryOperation {
		t.Helper()
		ready := waitImport(t, s, job.ID, "ready")
		if !s.editMu.TryLock() {
			t.Fatal("ready operation still holds editor lock")
		}
		defer s.editMu.Unlock()
		if _, err := os.Lstat(filepath.Join(s.root, ".rommeta", "catalog-write.lock")); !os.IsNotExist(err) {
			t.Fatalf("ready operation still holds catalog lock: %v", err)
		}
		return ready
	}
	ready := checkReady()
	request := func(route string, revision int, record bool, want int) {
		t.Helper()
		reply, _ := catalogCall(t, s, "/api/catalog/import-"+route, datImportAction{ID: job.ID, Revision: revision, History: record})
		if reply.Code != want {
			t.Fatal(reply.Code, reply.Body.String())
		}
	}
	request("apply", ready.Revision, true, 409)
	request("plan", ready.Revision, true, 202)
	ready = checkReady()
	r := ready.Summary.History
	if r == nil || r.Published || r.Cost.ChangedBytes == 0 || r.Cost.StageBytes == 0 || r.Cost.PeakBytes == 0 || r.Cost.Paths == 0 {
		t.Fatalf("missing history cost %#v", r)
	}
	if _, err := os.Stat(filepath.Join(s.root, ".rommeta", "history")); !os.IsNotExist(err) {
		t.Fatal("preview created history", err)
	}
	request("apply", ready.Revision, false, 409)
	request("apply", ready.Revision, true, 202)
	done := waitImport(t, s, job.ID, "succeeded")
	request("apply", ready.Revision, true, 202)
	rows, err := catalogfold.HistoryList(t.Context(), s.root, "", "")
	if err != nil || len(rows) != 1 || rows[0].Kind != "dat" || rows[0].Origin != "web" || !done.Summary.History.Published || done.Summary.History.ID != rows[0].ID {
		t.Fatal(rows, done, err)
	}
	if done.Summary.History.Cost.ChangedBytes != r.Cost.ChangedBytes {
		t.Fatal("different approved cost", done.Summary.History.Cost, r.Cost)
	}
}

func TestDATRecordedBrowserRejectsStaleInput(t *testing.T) {
	for _, which := range []string{"upload", "platform", "manual edit"} {
		t.Run(which, func(t *testing.T) {
			s, _ := importTestServer(t)
			w, job := uploadTestDAT(t, s, "sample.dat", []byte(webTestDAT))
			if w.Code != 202 {
				t.Fatal(w.Body.String())
			}
			ready := waitImport(t, s, job.ID, "ready")
			header := filepath.Join(s.root, "platforms", ready.Summary.Platform, "_platform.yaml")
			if which == "manual edit" {
				if err := os.MkdirAll(filepath.Dir(header), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(header, []byte("title: Original\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			reply, _ := catalogCall(t, s, "/api/catalog/import-plan", datImportAction{ID: job.ID, Revision: ready.Revision, History: true})
			if reply.Code != 202 {
				t.Fatal(reply.Body.String())
			}
			ready = waitImport(t, s, job.ID, "ready")
			if which == "upload" {
				if err := os.WriteFile(ready.path, []byte(strings.Replace(webTestDAT, "Orbit", "Another", 1)), 0600); err != nil {
					t.Fatal(err)
				}
			} else if which == "manual edit" {
				info, err := os.Stat(header)
				if err != nil {
					t.Fatal(err)
				}
				// Same size and mtime, no catalog revision marker.
				if err := os.WriteFile(header, []byte("title: Modified\n"), 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(header, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.MkdirAll(filepath.Join(s.root, "platforms", ready.Summary.Platform), 0755); err != nil {
					t.Fatal(err)
				}
			}
			reply, _ = catalogCall(t, s, "/api/catalog/import-apply", datImportAction{ID: job.ID, Revision: ready.Revision, History: true})
			if reply.Code != 202 {
				t.Fatal(reply.Body.String())
			}
			failed := waitImport(t, s, job.ID, "failed")
			if !strings.Contains(failed.Error, "changed") {
				t.Fatal(failed.Error)
			}
			if rows, err := catalogfold.HistoryList(t.Context(), s.root, "", ""); err != nil || len(rows) != 0 {
				t.Fatal(rows, err)
			}
			if _, err := os.Stat(filepath.Join(s.root, "platforms", ready.Summary.Platform, "Orbit")); !os.IsNotExist(err) {
				t.Fatal("stale platform published", err)
			}
		})
	}
}
