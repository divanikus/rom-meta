package cataloghistory

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"rommeta/internal/catalogtxn"
)

func migrationJournalSample(t *testing.T) sample {
	t.Helper()
	s := example(t, 1, false)
	if err := os.WriteFile(filepath.Join(s.staged, "Game000", "game.yaml"), []byte("schema_version: 2\ntitle: Game000\neditions: {base: {releases: {retail: {}}}}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var err error
	s.before, err = catalogtxn.InspectPayload(t.Context(), s.live)
	if err != nil {
		t.Fatal(err)
	}
	s.after, err = catalogtxn.InspectPayload(t.Context(), s.staged)
	if err != nil {
		t.Fatal(err)
	}
	s.changes.ExpectedRevision = s.before.Revision
	s.changes.Files = s.before.Diff(s.after)
	s.changes.Actions[0].Kind = "migrate"
	s.changes.BeforeSchema, s.changes.CatalogSchema = 1, 2
	return s
}

func TestMigrationManifestScope(t *testing.T) {
	s := migrationJournalSample(t)
	r := s.prepare(t)
	loaded, err := load(s.root, s.changes.ID)
	if err != nil || loaded.m.Version != 3 || loaded.m.BeforeContent != s.before.ContentDigest() || loaded.m.AfterContent != s.after.ContentDigest() {
		t.Fatal(err, loaded)
	}
	for name, change := range map[string]func(*manifest){
		"legacy manifest":  func(m *manifest) { m.Version = 2 },
		"missing source":   func(m *manifest) { m.Changes.BeforeSchema = 0 },
		"wrong direction":  func(m *manifest) { m.Changes.BeforeSchema, m.Changes.CatalogSchema = 2, 1 },
		"unknown kind":     func(m *manifest) { m.Changes.Actions[0].Kind = "edit" },
		"orphan inverse":   func(m *manifest) { m.Changes.Actions[0].Kind = "redo" },
		"missing digest":   func(m *manifest) { m.AfterContent = "" },
		"incomplete scope": func(m *manifest) { m.Changes.Actions[0].Inputs = []string{"Another"} },
		"no owner":         func(m *manifest) { m.Changes.Files[0].Path = "_platform.yaml" },
		"root index": func(m *manifest) {
			m.Changes.Files = append(m.Changes.Files, catalogtxn.Change{Path: "_index.sqlite", Before: m.Changes.Files[0].Before, After: m.Changes.Files[0].After})
		},
		"external register": func(m *manifest) {
			m.Changes.Files = append(m.Changes.Files, catalogtxn.Change{Path: "Another/fingerprints.yaml", Before: m.Changes.Files[0].Before, After: m.Changes.Files[0].After})
		},
		"delete":          func(m *manifest) { m.Changes.Files[0].After = nil },
		"platform change": func(m *manifest) { m.Changes.PlatformDelta = 1 },
		"binding":         func(m *manifest) { m.Changes.Binding = &m.Changes.Files[0] },
	} {
		t.Run(name, func(t *testing.T) {
			m := r.m
			m.Changes.Actions = slices.Clone(m.Changes.Actions)
			m.Changes.Files = slices.Clone(m.Changes.Files)
			change(&m)
			if err := m.validate(); err == nil {
				t.Fatal("unsafe migration accepted")
			}
		})
	}
}

func TestMigrationManifestRetention(t *testing.T) {
	s := migrationJournalSample(t)
	r := s.prepare(t)
	if err := os.Rename(s.live, s.backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(s.staged, s.live); err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.backup); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.stage); err != nil {
		t.Fatal(err)
	}
	cutoff := r.m.Created.Add(time.Hour)
	plan, err := PreviewExpiration(t.Context(), s.root, cutoff)
	if err != nil || len(plan.IDs) != 1 || plan.Objects != 1 {
		t.Fatal(plan, err)
	}
	if _, err := ApplyExpiration(t.Context(), s.root, cutoff, plan.Revision); err != nil {
		t.Fatal(err)
	}
	old, err := load(s.root, s.changes.ID)
	if err != nil || old.m.Version != 3 || old.m.Phase != expired {
		t.Fatal(old, err)
	}
}
