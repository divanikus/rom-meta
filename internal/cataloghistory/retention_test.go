package cataloghistory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"rommeta/internal/catalogtxn"
)

func duplicateRetentionRecord(t *testing.T, r *Record, phase string, at time.Time, predecessor string) *Record {
	t.Helper()
	m := r.m
	m.Changes.ID = catalogtxn.NewID()
	m.Phase = phase
	m.Created = at
	m.Changes.Reverses = predecessor
	if predecessor != "" {
		m.Changes.Actions = []catalogtxn.Action{{Kind: "undo", Inputs: []string{"Game000"}, Targets: []string{"Game000"}}}
	}
	raw, err := encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(r.root, m.Changes.ID, raw); err != nil {
		t.Fatal(err)
	}
	loaded, err := load(r.root, m.Changes.ID)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func TestHistoryExpirationSharingAndPending(t *testing.T) {
	s := example(t, 1, true)
	pending := s.prepare(t)
	old := duplicateRetentionRecord(t, pending, committed, pending.m.Created.Add(-time.Hour), "")
	before := pending.m.Created.Add(time.Hour)
	plan, err := PreviewExpiration(t.Context(), s.root, before)
	if err != nil || len(plan.IDs) != 1 || plan.IDs[0] != old.m.Changes.ID || plan.Objects != 0 || plan.Protected != 1 || plan.Usage.DeduplicatedBytes != pending.m.StoredBytes {
		t.Fatal(plan, err)
	}
	again, err := PreviewExpiration(t.Context(), s.root, before)
	if err != nil || !reflect.DeepEqual(plan, again) {
		t.Fatal(again, err)
	}
	if out, err := ApplyExpiration(t.Context(), s.root, before, plan.Revision); err != nil || !out.Applied {
		t.Fatal(out, err)
	}
	if err := pending.objectsOK(); err != nil {
		t.Fatal(err)
	}
	if err := pending.Abort(); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyExpiration(t.Context(), s.root, before, plan.Revision); err == nil {
		t.Fatal("stale approval accepted")
	}
	plan, err = PreviewExpiration(t.Context(), s.root, before)
	if err != nil || plan.Bytes != pending.m.StoredBytes || len(plan.IDs) != 0 || plan.Objects != 4 {
		t.Fatal(plan, err)
	}
	if _, err := ApplyExpiration(t.Context(), s.root, before, plan.Revision); err != nil {
		t.Fatal(err)
	}
	usage, err := StorageUsage(t.Context(), s.root)
	if err != nil || usage.Expired != 1 || usage.Objects != 0 || usage.ManifestBytes == 0 || usage.ObjectBytes != 0 {
		t.Fatal(usage, err)
	}
	rows, err := Inspect(s.root)
	if err != nil || len(rows) != 2 || rows[0].State != aborted || rows[1].State != expired {
		t.Fatal(rows, err)
	}
	if err := Reconcile(t.Context(), s.root, "Console"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.live, "Game000", "game.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryExpirationAncestorAndCutoff(t *testing.T) {
	s := example(t, 1, false)
	r := s.prepare(t)
	if err := r.Abort(); err != nil {
		t.Fatal(err)
	}
	old := duplicateRetentionRecord(t, r, committed, r.m.Created.Add(-2*time.Hour), "")
	later := duplicateRetentionRecord(t, r, committed, r.m.Created.Add(-time.Hour), old.m.Changes.ID)
	plan, err := PreviewExpiration(t.Context(), s.root, later.m.Created)
	if err != nil || len(plan.IDs) != 0 || plan.Protected != 2 {
		t.Fatal(plan, err)
	}
	plan, err = PreviewExpiration(t.Context(), s.root, r.m.Created)
	if err != nil || len(plan.IDs) != 2 || plan.IDs[0] != later.m.Changes.ID || plan.IDs[1] != old.m.Changes.ID {
		t.Fatal(plan, err)
	}
	if _, err := ApplyExpiration(t.Context(), s.root, r.m.Created.Add(time.Hour), plan.Revision); err == nil {
		t.Fatal("same revision with different cutoff")
	}
}

func TestHistoryExpirationInterruptionAndDamage(t *testing.T) {
	for _, kind := range []string{"expired before sweep", "damaged record", "damaged object", "wrong bucket", "cancelled", "late reference"} {
		t.Run(kind, func(t *testing.T) {
			s := example(t, 1, false)
			r := s.prepare(t)
			if err := r.Abort(); err != nil {
				t.Fatal(err)
			}
			r = duplicateRetentionRecord(t, r, committed, r.m.Created, "")
			cutoff := time.Now().UTC().Add(time.Hour)
			plan, err := planRetention(t.Context(), s.root, cutoff)
			if err != nil || len(plan.remove) != 1 {
				t.Fatal(plan, err)
			}
			name, err := objectPath(plan.remove[0])
			if err != nil {
				t.Fatal(err)
			}
			obj := filepath.Join(s.root, name)
			ctx := t.Context()
			switch kind {
			case "expired before sweep", "late reference":
				m := r.m
				m.Phase = expired
				raw, err := encode(m)
				if err != nil {
					t.Fatal(err)
				}
				if err := writeRecord(s.root, m.Changes.ID, raw); err != nil {
					t.Fatal(err)
				}
				if kind == "late reference" {
					duplicateRetentionRecord(t, r, committed, cutoff.Add(time.Hour), "")
					if err := plan.sweep(ctx, s.root); err == nil {
						t.Fatal("late reference ignored")
					}
					break
				}
				fresh, err := PreviewExpiration(ctx, s.root, cutoff)
				if err != nil || len(fresh.IDs) != 0 || fresh.Usage.OrphanBytes != r.m.StoredBytes || fresh.Objects != 1 {
					t.Fatal(fresh, err)
				}
				if _, err := ApplyExpiration(ctx, s.root, cutoff, fresh.Revision); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(obj); !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return
			case "damaged record":
				if err := writeRecord(s.root, r.m.Changes.ID, []byte("{}")); err != nil {
					t.Fatal(err)
				}
			case "damaged object":
				if err := os.WriteFile(obj, []byte("broken"), 0600); err != nil {
					t.Fatal(err)
				}
			case "wrong bucket":
				if err := os.WriteFile(filepath.Join(filepath.Dir(obj), "other"), []byte("unknown"), 0600); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if _, err := ApplyExpiration(ctx, s.root, cutoff, plan.Revision); err == nil {
				t.Fatal("unsafe expiration succeeded")
			}
			if _, err := os.Stat(obj); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHistoryExpirationEmpty(t *testing.T) {
	root := t.TempDir()
	if _, err := ParseCutoff("2026-13-50"); err == nil {
		t.Fatal("invalid date accepted")
	}
	cutoff, err := ParseCutoff("2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	u, err := StorageUsage(t.Context(), root)
	if err != nil || u != (Usage{}) {
		t.Fatal(u, err)
	}
	p, err := PreviewExpiration(t.Context(), root, cutoff)
	if err != nil || p.Applied || len(p.IDs) != 0 || p.Objects != 0 {
		t.Fatal(p, err)
	}
	if f, err := os.ReadDir(root); err != nil || len(f) > 0 {
		t.Fatal(f, err)
	}
}

func TestHistoryExpirationKeepsMAMEBindingAndRejectsStalePreview(t *testing.T) {
	s := example(t, 1, false)
	r := s.prepare(t)
	if err := r.Abort(); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().UTC().Add(time.Hour)
	old := duplicateRetentionRecord(t, r, committed, r.m.Created, "")
	// The binding's original bytes have no other retained references. Start
	// with an orphan to prove a stale deletion list cannot remove them.
	if err := os.WriteFile(filepath.Join(s.live, "catalog.yaml"), []byte("snapshot: test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hash, size, _, err := storeObject(s.root, s.live, "catalog.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	initial, err := PreviewExpiration(t.Context(), s.root, cutoff)
	if err != nil || initial.Objects != 2 || initial.Usage.OrphanBytes != size {
		t.Fatal(initial, err)
	}
	m := r.m
	m.Version = 2
	m.Phase = committed
	m.Created = cutoff.Add(time.Hour)
	m.Backup = "backups/Arcade.fold-backup-test"
	m.Changes.ID = catalogtxn.NewID()
	m.Changes.Platform = "Arcade"
	m.Changes.Actions = []catalogtxn.Action{{Kind: "mame"}}
	m.Changes.Binding = &catalogtxn.Change{Path: "bindings/romsets/mame/test/catalog.yaml", Before: &catalogtxn.State{Mode: 0600, Size: size, SHA256: hash}, After: m.Changes.Files[0].Before}
	m.Changes.Files = []catalogtxn.Change{{Path: "New/game.yaml", After: m.Changes.Files[0].Before}}
	raw, err := encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(s.root, m.Changes.ID, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyExpiration(t.Context(), s.root, cutoff, initial.Revision); err == nil {
		t.Fatal("new transaction did not invalidate preview")
	}
	plan, err := PreviewExpiration(t.Context(), s.root, cutoff)
	if err != nil || plan.Usage.OrphanBytes != 0 || plan.Objects != 1 || len(plan.IDs) != 1 || plan.IDs[0] != old.m.Changes.ID || plan.Protected != 1 || plan.Usage.LogicalBytes != r.m.StoredBytes+size {
		t.Fatal(plan, err)
	}
	m.StoredBytes += size
	raw, err = encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(s.root, m.Changes.ID, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyExpiration(t.Context(), s.root, cutoff, plan.Revision); err == nil {
		t.Fatal("changed manifest did not invalidate preview")
	}
	plan, err = PreviewExpiration(t.Context(), s.root, cutoff)
	if err != nil || len(plan.IDs) != 1 {
		t.Fatal(plan, err)
	}
	if _, err := ApplyExpiration(t.Context(), s.root, cutoff, plan.Revision); err != nil {
		t.Fatal(err)
	}
	if err := verifyObject(s.root, hash); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryExpirationMissingPredecessor(t *testing.T) {
	s := example(t, 1, false)
	r := s.prepare(t)
	if err := r.Abort(); err != nil {
		t.Fatal(err)
	}
	old := duplicateRetentionRecord(t, r, committed, r.m.Created, "")
	later := duplicateRetentionRecord(t, r, committed, r.m.Created.Add(time.Hour), old.m.Changes.ID)
	cutoff := later.m.Created.Add(time.Hour)
	if _, err := PreviewExpiration(t.Context(), s.root, cutoff); err != nil {
		t.Fatal(err)
	}
	name, err := manifestPath(old.m.Changes.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.root, name)); err != nil {
		t.Fatal(err)
	}
	if _, err := PreviewExpiration(t.Context(), s.root, cutoff); err == nil {
		t.Fatal("missing predecessor ignored")
	}
	if err := later.objectsOK(); err != nil {
		t.Fatal(err)
	}
}
