package enrichment

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	cy "rommeta/internal/catalogyaml"
	"rommeta/internal/igdb"
	"rommeta/internal/store"
)

func nativeIGDBFixture(t *testing.T, body string, query func(string) string) (Options, string, *atomic.Int32) {
	t.Helper()
	root := t.TempDir()
	o := Options{DataRoot: root, Platform: "Sega - Game Gear", Edition: "plus"}
	path := filepath.Join(root, "platforms", o.Platform, "Game", "game.yaml")
	calls := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fmt.Fprint(w, `{"access_token":"synthetic","token_type":"bearer","expires_in":3600}`)
		case "/games":
			calls.Add(1)
			body, _ := io.ReadAll(r.Body)
			fmt.Fprint(w, query(string(body)))
		default:
			t.Errorf("unexpected IGDB path %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	for name, content := range map[string]string{
		path: body,
		filepath.Join(root, "config", "sources.yaml"): fmt.Sprintf("sources:\n  igdb:\n    credentials:\n      type: secrets\n      client_id: client_id\n      client_secret: client_secret\n    oauth:\n      token_url: %s/token\n      grant_type: client_credentials\n    api:\n      base_url: %s\n      rate_limit_per_second: 1000\n", srv.URL, srv.URL),
		filepath.Join(root, "config", "secrets.yaml"): "sources:\n  igdb:\n    client_id: synthetic-client\n    client_secret: synthetic-secret\n",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return o, path, calls
}

func TestNativeIGDBLinkReview(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint("packed-", packed), func(t *testing.T) { checkNativeIGDBLinkReview(t, packed) })
	}
}

func checkNativeIGDBLinkReview(t *testing.T, packed bool) {
	const original = `# owner
schema_version: 2
title: Game
manual:
  annotation: game-wide
  description: Keep owner description
  provider_references:
    igdb:
      - {source: hasheous, from_id: 98, action: suppress, reason: Inherited, evidence: ["https://example.com/98"]}
      - {source: hasheous, from_id: 99, action: suppress, reason: General, evidence: ["https://example.com/99"]}
editions:
  base:
    releases: {original: {}}
    sources:
      hasheous: {matches: [{igdb_id: 11}]}
  plus:
    releases: {regional: {}}
    manual:
      annotation: edition-only
      provider_references:
        igdb:
          - {source: hasheous, from_id: 99, action: replace, to_id: 100, reason: Specific, evidence: ["https://example.com/99"]}
    sources:
      hasheous: {matches: [{igdb_id: 10, extra: keep}]}
      igdb: {status: not_found, checked_at: original}
`
	o, path, calls := nativeIGDBFixture(t, original, func(query string) string {
		if query != "fields id,name,slug,url,platforms.id,platforms.name; where id = (20); limit 500;" {
			t.Errorf("unexpected query %q", query)
		}
		return `[{"id":20,"name":"Game Plus","slug":"game-plus","url":"https://www.igdb.com/games/game-plus","platforms":[{"id":35,"name":"Game Gear"}]}]`
	})
	if packed {
		catalogfstest.Pack(t, filepath.Dir(filepath.Dir(path)))
	}
	o.LinkReview, o.RefreshLinks = filepath.Join(o.DataRoot, "review.json"), true
	review := func(sha, key string) {
		input := fmt.Sprintf(`{"schema_version":2,"platform":"Sega - Game Gear","platform_id":35,"entries":[{"game":"platforms/Sega - Game Gear/Game","edition":%q,"expected_sha256":%q,"from_id":10,"to_id":20,"action":"replace","reason":"Reviewed","evidence":["https://www.igdb.com/games/game-plus"]}]}`, key, sha)
		if err := os.WriteFile(o.LinkReview, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
	}
	job := Job{Source: "igdb", Type: "metadata"}
	run := func() (igdb.ImportResult, error) {
		result, err := Run(job, o, store.SourcesConfig{}, nil)
		typed, _ := result.(igdb.ImportResult)
		return typed, err
	}
	realSHA := fmt.Sprintf("%x", sha256.Sum256([]byte(original)))
	review(strings.Repeat("0", 64), "plus")
	if _, err := run(); err == nil || !strings.Contains(err.Error(), "source SHA differs") || calls.Load() != 0 {
		t.Fatalf("stale source review: calls=%d, err=%v", calls.Load(), err)
	}
	review(realSHA, "base")
	if _, err := run(); err == nil || calls.Load() != 0 {
		t.Fatalf("review outside selected edition: calls=%d, err=%v", calls.Load(), err)
	}
	review(realSHA, "plus")
	out, err := run()
	raw, readErr := catalogfs.ReadFile(path)
	if err != nil || readErr != nil || !bytes.Equal(raw, []byte(original)) || out.WrittenFileCount != 0 || !strings.Contains(strings.Join(out.LinkRows, "\n"), "Game / plus | replace") || calls.Load() != 1 {
		t.Fatalf("preview = %+v, %v, %v; %s", out, err, readErr, raw)
	}

	o.Apply = true
	out, err = run()
	raw, readErr = catalogfs.ReadFile(path)
	if err != nil || readErr != nil || out.WrittenFileCount != 1 || calls.Load() != 1 {
		t.Fatalf("apply = %+v, %v, %v; %s", out, err, readErr, raw)
	}
	for _, keep := range []string{"# owner", "annotation: game-wide", "annotation: edition-only", "checked_at: original", "igdb_id: 10", "igdb_id: 11", "extra: keep", "capture: identity-links", "igdb_id: \"20\"", "provider_references:", "action: replace"} {
		if !bytes.Contains(raw, []byte(keep)) {
			t.Fatalf("missing %q in %s", keep, raw)
		}
	}
	resultDoc, err := cy.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	editions := cy.Value(resultDoc.Root(), "editions")
	if igdbSource(resultDoc.Root()) != nil || igdbSource(cy.Value(editions, "base")) != nil || len(igdbMatches(cy.Value(editions, "plus"))) != 1 {
		t.Fatalf("incorrect source ownership: %s", raw)
	}
	decisionReasons := func(node *yaml.Node) map[string]string {
		manual := cy.Value(node, "manual")
		if list := cy.Value(cy.Value(manual, "provider_references"), "igdb"); list != nil {
			reasons := map[string]string{}
			for _, row := range list.Content {
				id := cy.Scalar(cy.Value(row, "from_id"))
				if _, exists := reasons[id]; exists {
					t.Fatalf("duplicate reference for %q", id)
				}
				reasons[id] = cy.Scalar(cy.Value(row, "reason"))
			}
			return reasons
		}
		return nil
	}
	local := decisionReasons(cy.Value(editions, "plus"))
	if len(local) != 2 || local["99"] != "Specific" || local["10"] != "Reviewed" {
		t.Fatalf("incorrect physical edition decisions: %v", local)
	}
	card, err := cm.Decode("Game", raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := cm.Projection(card, "plus", "")
	if err != nil {
		t.Fatal(err)
	}
	manual := cy.Value(projected, "manual")
	reasons := decisionReasons(projected)
	if cy.Scalar(cy.Value(manual, "description")) != "Keep owner description" ||
		cy.Scalar(cy.Value(manual, "annotation")) != "edition-only" ||
		len(reasons) != 3 || reasons["98"] != "Inherited" || reasons["99"] != "Specific" || reasons["10"] != "Reviewed" {
		t.Fatalf("incorrect projected decisions: %v, %v", manual, reasons)
	}
	if err = os.Remove(filepath.Join(o.DataRoot, "config", "secrets.yaml")); err != nil {
		t.Fatal(err)
	}
	out, err = run()
	if err != nil || out.WrittenFileCount != 0 || out.SkippedExistingCount != 1 || calls.Load() != 1 {
		t.Fatalf("repeat = %+v, %v", out, err)
	}
}

func TestNativeIGDBRelationshipsKeepOwnersAndSelection(t *testing.T) {
	const original = `schema_version: 2
title: Game
sources:
  igdb:
    matches:
      - {igdb_id: 9, title: Shared}
      - {igdb_id: 10, targets: [{edition: plus}], custom: keep}
editions:
  base:
    releases: {original: {}}
    sources:
      igdb: {matches: [{igdb_id: 11}]}
  plus:
    sources:
      igdb: {matches: [{igdb_id: 12, custom: keep}]}
    releases:
      regional:
        sources:
          igdb: {matches: [{igdb_id: 13, title: Regional}]}
`
	o, path, calls := nativeIGDBFixture(t, original, func(query string) string {
		if !strings.Contains(query, "where id = (10,12,13)") {
			t.Errorf("unexpected query %q", query)
		}
		return `[{"id":10,"version_parent":9},{"id":12,"game_type":{"type":"Port"},"parent_game":9},{"id":13}]`
	})
	o.RefreshRelations = true
	job := Job{Type: "metadata", Source: "igdb"}
	out, err := Run(job, o, store.SourcesConfig{}, nil)
	raw, readErr := catalogfs.ReadFile(path)
	if err != nil || readErr != nil || calls.Load() != 0 || !bytes.Equal(raw, []byte(original)) || out.(igdb.ImportResult).SelectedGameCount != 1 {
		t.Fatalf("preview = %+v, %v, %v; %s", out, err, readErr, raw)
	}
	o.Apply = true
	out, err = Run(job, o, store.SourcesConfig{}, nil)
	if err != nil || calls.Load() != 1 || out.(igdb.ImportResult).WrittenFileCount != 1 {
		t.Fatalf("apply = %+v, %v", out, err)
	}
	raw, err = catalogfs.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := cy.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	verify := func(match *yaml.Node, id, relation, preserved string) {
		t.Helper()
		list := cy.Value(match, "relationships")
		actual := ""
		if list != nil && len(list.Content) == 1 {
			actual = cy.Scalar(cy.Value(list.Content[0], "type"))
		}
		if cy.Scalar(cy.Value(match, "igdb_id")) != id || actual != relation || (id == "13") != (list != nil && len(list.Content) == 0) || preserved != "" && cy.Scalar(cy.Value(match, preserved)) == "" {
			t.Fatalf("unexpected match for %s in %s", id, raw)
		}
	}
	editions := cy.Value(doc.Root(), "editions")
	plus := cy.Value(editions, "plus")
	verify(igdbMatches(doc.Root())[0], "9", "", "title")
	verify(igdbMatches(doc.Root())[1], "10", "edition_of", "custom")
	verify(igdbMatches(cy.Value(editions, "base"))[0], "11", "", "")
	verify(igdbMatches(plus)[0], "12", "port_of", "custom")
	verify(igdbMatches(cy.Value(cy.Value(plus, "releases"), "regional"))[0], "13", "", "title")
	out, err = Run(job, o, store.SourcesConfig{}, nil)
	if err != nil || out.(igdb.ImportResult).WrittenFileCount != 0 || calls.Load() != 1 {
		t.Fatalf("repeat = %+v, %v", out, err)
	}
}
