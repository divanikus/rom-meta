package serveui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/enrichment"
	"rommeta/internal/launchbox"
	"rommeta/internal/store"
	"rommeta/internal/taskprogress"
)

func recordedEnrichmentPlan(t *testing.T, s *server, job enrichmentSelection) libraryOperation {
	t.Helper()
	choices, _, _, err := s.enrichmentChoices("segacd")
	if err != nil {
		t.Fatal(err)
	}
	in := enrichmentRequest{Platform: "segacd", History: true, Revision: choices.Revision, Jobs: []enrichmentSelection{job}}
	in.Platforms = []string{"segacd", "Other"}
	if w, _ := catalogCall(t, s, "/api/catalog/enrichment-plan", in); w.Code != 400 {
		t.Fatal("multi-platform history allowed", w.Body.String())
	}
	in.Platforms = nil
	w, _ := catalogCall(t, s, "/api/catalog/enrichment-plan", in)
	var op libraryOperation
	if err = json.Unmarshal(w.Body.Bytes(), &op); err != nil || w.Code != 202 || op.Enrichment == nil || !op.Enrichment.History || op.Enrichment.StageBytes <= 0 {
		t.Fatal(err, w.Body.String())
	}
	return op
}

func TestEnrichmentHistoryFailureRetryAndUndo(t *testing.T) {
	s, _ := enrichmentTestServer(t)
	path := filepath.Join("platforms", "segacd", "Orbit", "game.yaml")
	read := func() string {
		data, err := os.ReadFile(filepath.Join(s.root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	original := read()
	var calls atomic.Int32
	s.enrichRun = func(job enrichment.Job, o enrichment.Options, c store.SourcesConfig, p taskprogress.Func) (any, error) {
		if !o.History || o.CatalogRoot == "" || o.CatalogRoot == s.root || o.DataRoot != s.root || o.Platform != "segacd" {
			return nil, errors.New("incorrect catalog isolation")
		}
		if _, err := os.Stat(filepath.Join(o.CatalogRoot, "config", "secrets.yaml")); !os.IsNotExist(err) {
			return nil, errors.New("secrets in staging")
		}
		if err := os.WriteFile(filepath.Join(o.CatalogRoot, path), []byte(original+"description: fetched\n"), 0644); err != nil {
			return nil, err
		}
		result := launchbox.ImportResult{WrittenFileCount: 1}
		if calls.Add(1) == 1 {
			return result, errors.New("synthetic provider interruption")
		}
		return result, nil
	}
	op := recordedEnrichmentPlan(t, s, enrichmentSelection{"launchbox", "metadata"})
	if calls.Load() != 0 {
		t.Fatal("plan contacted provider")
	}
	if err := s.beginEnrichment(op.ID, op.Revision); err != nil {
		t.Fatal(err)
	}
	first := waitImport(t, s, op.ID, "failed").Enrichment.Jobs[0]
	if first.History == nil || first.History.Published || first.Counts.Written != 0 || !strings.Contains(first.Error, "not published") || read() != original {
		t.Fatal(first)
	}
	retry, err := s.retryEnrichmentTask(op.ID, 0)
	if err != nil || !retry.Enrichment.History {
		t.Fatal(err, retry)
	}
	done := waitImport(t, s, retry.ID, "succeeded").Enrichment.Jobs[0]
	if done.History == nil || !done.History.Published || done.Counts.Written != 1 || read() == original {
		t.Fatal(done)
	}
	undoFetch(t, s.root, done.History.ID, "provider")
	if read() != original {
		t.Fatal("provider undo differs from initial document")
	}
}

func undoFetch(t *testing.T, root, id, kind string) {
	t.Helper()
	e, err := catalogfold.PreviewReverse(t.Context(), root, id)
	if err != nil || !e.Eligible || e.Kind != kind {
		t.Fatal(e, err)
	}
	if _, err := catalogfold.ApplyReverse(t.Context(), root, id, e.Action, e.Revision, "web", false); err != nil {
		t.Fatal(err)
	}
}

func TestEnrichmentHistoryArtworkRoundTrip(t *testing.T) {
	s, _ := enrichmentTestServer(t)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(picture.Bytes())
	}))
	defer provider.Close()
	game := filepath.Join(s.root, "platforms", "segacd", "Orbit")
	writeEnrichmentFixture(t, filepath.Join(game, "game.yaml"), fmt.Sprintf("schema_version: 1\ntitle: Orbit\nreleases:\n  Orbit (USA):\n    title: Orbit\nsources:\n  igdb:\n    matches:\n      - release: Orbit (USA)\n        title: Orbit\n        media:\n          box_front:\n            - url: %s/box.png\n              region: USA\n", provider.URL))
	var id string
	for pass := 0; pass < 2; pass++ {
		op := recordedEnrichmentPlan(t, s, enrichmentSelection{"igdb", "artwork"})
		if calls.Load() != int32(pass) {
			t.Fatal("unexpected provider request")
		}
		if err := s.beginEnrichment(op.ID, op.Revision); err != nil {
			t.Fatal(err)
		}
		job := waitImport(t, s, op.ID, "succeeded").Enrichment.Jobs[0]
		if job.History == nil || job.History.Published != (pass == 0) || calls.Load() != 1 {
			t.Fatal(job, calls.Load())
		}
		if pass == 0 {
			id = job.History.ID
		}
	}
	if _, err := os.Stat(filepath.Join(game, "media")); err != nil {
		t.Fatal(err)
	}
	undoFetch(t, s.root, id, "media")
	if _, err := os.Stat(filepath.Join(game, "media")); !os.IsNotExist(err) {
		t.Fatal("media not reverted", err)
	}
}
