package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFetchHistoryScopeOfflinePreviewAndApply(t *testing.T) {
	root := t.TempDir()
	var data bytes.Buffer
	zw := zip.NewWriter(&data)
	f, err := zw.Create("Metadata.xml")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(f, "<LaunchBox><Game><DatabaseID>42</DatabaseID><Name>Orbit</Name><Platform>Sega CD</Platform><Developer>Test Studio</Developer></Game></LaunchBox>")
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.Write(data.Bytes()) }))
	defer provider.Close()
	writeFetchFixture(t, filepath.Join(root, "config", "sources.yaml"), "sources:\n  launchbox:\n    snapshot:\n      url: "+provider.URL+"/Metadata.zip\nfetch:\n  metadata: [launchbox]\n")
	writeFetchFixture(t, filepath.Join(root, "platforms", "segacd", "_platform.yaml"), "name: Sega CD\n")
	game := filepath.Join(root, "platforms", "segacd", "Orbit", "game.yaml")
	writeFetchFixture(t, game, "schema_version: 1\ntitle: Orbit\nreleases:\n  Orbit (USA):\n    title: Orbit\n    regions: [USA]\n")
	args := []string{"--history", "--data-root", root, "--type", "metadata", "--source", "launchbox"}
	if err := runFetch(args); err == nil || !strings.Contains(err.Error(), "--platform") {
		t.Fatal(err)
	}
	args = append(args, "--platform", "segacd")
	if err := runFetch(append(args, "--plan", "external.jsonl")); err == nil {
		t.Fatal("allowed external plan")
	}
	if err := runFetch(args); err != nil || calls.Load() != 0 {
		t.Fatal(err, calls.Load())
	}
	if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); !os.IsNotExist(err) {
		t.Fatal("preview created history", err)
	}
	if err := runFetch(append(args, "--apply")); err != nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
	got, err := os.ReadFile(game)
	if err != nil || !strings.Contains(string(got), "Test Studio") {
		t.Fatal(err, string(got))
	}
	if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); err != nil {
		t.Fatal(err)
	}
}
