package cataloghistory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogtxn"
)

func TestMetadataPreparationBarrier(t *testing.T) {
	for _, tc := range []string{"success", "unavailable", "sync-failure", "stage-file", "stage-parent", "object", "fanout", "legacy"} {
		t.Run(tc, func(t *testing.T) {
			s := example(t, 2, false)
			before, err := catalogtxn.InspectMetadata(t.Context(), s.live)
			if err != nil {
				t.Fatal(err)
			}
			after, err := catalogtxn.InspectMetadata(t.Context(), s.staged)
			if err != nil {
				t.Fatal(err)
			}
			c := s.changes
			c.Files = before.Diff(after)
			c.ExpectedRevision = before.Revision
			c.BeforeSchema, c.CatalogSchema = 1, 2
			c.Actions = []catalogtxn.Action{{Kind: "migrate", Inputs: []string{"Game000", "Game001"}, Targets: []string{"Game000", "Game001"}}}
			r := Record{root: s.root, m: manifest{Version: 4, Changes: c}}
			if tc == "legacy" {
				r.m.Version = 3
			}
			failure := errors.New("injected mount or I/O error")
			object, _ := objectPath(c.Files[0].Before.SHA256)
			paths := map[string]string{
				"stage-file":   filepath.Join(s.staged, "Game000", "game.yaml"),
				"stage-parent": filepath.Join(s.root, ".rommeta"),
				"object":       filepath.Join(s.root, filepath.FromSlash(object)),
				"fanout":       filepath.Dir(filepath.Join(s.root, filepath.FromSlash(object))),
			}
			flushes := 0
			var fd *os.File
			checked := map[string]bool{}
			factory := func(root string, dirs ...string) (*metadataFlush, error) {
				if tc == "legacy" {
					t.Fatal("legacy operation requested group flush")
				}
				if tc == "unavailable" {
					return nil, nil
				}
				fd, err = os.Open(root)
				if err != nil {
					return nil, err
				}
				return &metadataFlush{file: fd, check: func(f *os.File) error {
					p := filepath.Clean(f.Name())
					checked[p] = true
					if p == paths[tc] {
						return failure
					}
					return nil
				}, syncfs: func(n int) error {
					flushes++
					if n != int(fd.Fd()) {
						t.Fatal("lost descriptor")
					}
					if _, err := readRecord(root, c.ID); !os.IsNotExist(err) {
						t.Fatal("prepared too early", err)
					}
					if tc == "success" || tc == "sync-failure" {
						if err := r.objectsOK(); err != nil {
							t.Fatal("flush before objects", err)
						}
						for _, p := range paths {
							if !checked[p] {
								t.Fatalf("missing mount check for %s", p)
							}
						}
					}
					if tc == "sync-failure" {
						return failure
					}
					return nil
				}}, nil
			}
			err = r.prepareObjects(t.Context(), s.live, s.staged, s.stage, factory)
			wantFailure := tc != "success" && tc != "legacy" && tc != "unavailable"
			if wantFailure && !errors.Is(err, failure) || !wantFailure && err != nil {
				t.Fatal(err)
			}
			if tc == "legacy" || tc == "unavailable" {
				if flushes != 0 {
					t.Fatal("used unavailable barrier")
				}
			} else {
				if flushes != 1 {
					t.Fatal("expected one filesystem flush", flushes)
				}
				if fd.Fd() != ^uintptr(0) {
					t.Fatal("mount descriptor leaked")
				}
			}
			if !wantFailure {
				if err := r.objectsOK(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestMetadataBarrierPreservesWriteErrors(t *testing.T) {
	root, _ := storageFixture(t)
	r, err := checkedRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	want := errors.New("mount no longer matches")
	barrier := &metadataFlush{check: func(f *os.File) error { return want }}
	if _, _, err := barrier.stageBytes(r, objects, "object-", strings.NewReader("private")); !errors.Is(err, want) {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(root, objects))
	if err != nil || len(files) != 0 {
		t.Fatal("unexpected object", files, err)
	}
	if err := barrier.directory(filepath.Join(root, transactions)); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if err := barrier.directory(filepath.Join(root, "absent")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
