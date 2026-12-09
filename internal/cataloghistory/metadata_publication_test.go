package cataloghistory

import (
	"errors"
	"os"
	"testing"

	"rommeta/internal/catalogtxn"
)

func TestMetadataPublicationBarrierFailure(t *testing.T) {
	ctx := t.Context()
	s := example(t, 1, false)
	before, err := catalogtxn.InspectMetadata(ctx, s.live)
	if err != nil {
		t.Fatal(err)
	}
	after, err := catalogtxn.InspectMetadata(ctx, s.staged)
	if err != nil {
		t.Fatal(err)
	}
	c := s.changes
	c.BeforeSchema, c.CatalogSchema = 1, 2
	c.Actions[0].Kind = "migrate"
	c.ExpectedRevision = before.Revision
	c.Files = before.Diff(after)
	r, err := Prepare(ctx, s.root, s.stage, "", false, c, before, after)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.beginMetadata(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(s.root)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	failure := errors.New("filesystem sync failed")
	calls := 0
	b := &metadataFlush{file: f, syncfs: func(int) error { calls++; return failure }}
	// Even an entirely consumed prefix needs a durable flush on recovery.
	for _, n := range []int{0, len(c.Files)} {
		if err = r.publishDocuments(ctx, n, b); !errors.Is(err, failure) {
			t.Fatal(err)
		}
		pending, err := load(s.root, c.ID)
		if err != nil || !pending.Prepared() {
			t.Fatal("committed despite failed flush", err)
		}
		if id, err := pendingID(s.root); err != nil || id != c.ID {
			t.Fatal(id, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	p, err := RecoverMigration(ctx, s.root, c.ID, "", nil)
	if err != nil || p.Action != "finalize" {
		t.Fatal(p, err)
	}
	p, err = RecoverMigration(ctx, s.root, c.ID, p.Revision, func(string) error { return nil })
	if err != nil || !p.Applied {
		t.Fatal(p, err)
	}
	if id, err := pendingID(s.root); err != nil || id != "" {
		t.Fatal(id, err)
	}
}
