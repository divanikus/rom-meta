package catalogfold

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/taskprogress"
)

func migrationFixture(t *testing.T, packed bool) (string, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console")
	card := filepath.Join(dir, "_Orbit")
	if err := os.MkdirAll(card, 0755); err != nil {
		t.Fatal(err)
	}
	game := "# Original\r\ntitle: Orbit\r\ndefault_release: plus\r\nowner: {note: keep}\r\nreleases: {retail: {custom: [42]}, plus: {}}\r\nvariants: {fan: {kind: translation, based_on: plus}, mod: {kind: hack, based_on: fan}, free: {kind: hack}}\r\nsources: {openvgdb: {matches: [{releases: [{release: plus, region: USA, openvgdb_rom: {id: 42}}]}]}}\r\n"
	fp := "roms: [{release: plus, file: {name: sample.bin}}, {variant: fan, file: {name: patch.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}}]\n"
	files := map[string]string{"game.yaml": game, "fingerprints.yaml": fp, "notes.txt": "owner notes\n"}
	if packed {
		migrationWrite(t, filepath.Join(dir, catalogfs.Marker), catalogfs.MarkerContent)
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for n, data := range files {
			w, err := z.Create(n)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		migrationWrite(t, filepath.Join(card, "metadata.zip"), buf.String())
	} else {
		for n, s := range files {
			migrationWrite(t, filepath.Join(card, n), s)
		}
	}
	migrationWrite(t, filepath.Join(dir, "_catalog.yaml"), "schema_version: 0\nopaque: ['0001']\n")
	migrationWrite(t, filepath.Join(dir, "_platform.yaml"), "# Header\nschema_version: 1\nname: Console\n")
	migrationWrite(t, filepath.Join(dir, "extra.txt"), "alpha")
	return root, dir
}

func migrationWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func migrationDigest(t *testing.T, dir string) string {
	t.Helper()
	tree, err := catalogtxn.InspectPayload(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return tree.ContentDigest()
}

func TestMigrateCompleteRoundTrip(t *testing.T) {
	for _, layout := range []string{"packed", "loose"} {
		t.Run(layout, func(t *testing.T) {
			root, dir := migrationFixture(t, layout == "packed")
			before := migrationDigest(t, dir)
			ctx := t.Context()
			review := filepath.Join(t.TempDir(), "review.yaml")
			const decisions = "platform: Console\neditions: [{from: _Orbit, game: _Orbit, edition: expanded, releases: [plus]}]\n"
			migrationWrite(t, review, decisions)
			opts := MigrationOptions{ReviewPath: review}
			p, err := Migrate(ctx, root, "Console", opts)
			if err != nil || p.Revision == "" || p.Cost.Paths < 3 || p.Cost.NewBytes == 0 || p.Cards != 1 {
				t.Fatalf("%+v %v", p, err)
			}
			again, err := Migrate(ctx, root, "Console", opts)
			if err != nil || again.Revision != p.Revision || before != migrationDigest(t, dir) {
				t.Fatal(again, err)
			}
			if _, err = os.Stat(filepath.Join(root, ".rommeta")); !os.IsNotExist(err) {
				t.Fatal("preview created runtime")
			}
			opts.Apply, opts.Revision = true, p.Revision
			migrationWrite(t, review, decisions+"# changed\n")
			if _, err = Migrate(ctx, root, "Console", opts); err == nil {
				t.Fatal("review drift accepted")
			}
			migrationWrite(t, review, decisions)
			done, err := Migrate(ctx, root, "Console", opts)
			if err != nil || !done.Published || done.ID == "" {
				t.Fatalf("%+v %v", done, err)
			}
			after := migrationDigest(t, dir)
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 1 {
				t.Fatal(err)
			}
			c := cards[0]
			if c.Game.Extra["owner"].Kind == 0 || c.Game.Editions["base"].Releases["retail"].Extra["custom"].Kind == 0 || c.Game.Variants["fan"].BasedOn.Edition != "expanded" || c.Game.Variants["mod"].BasedOn.Variant != "fan" || c.Game.Variants["free"].BasedOn != nil || c.Fingerprints.Items[0].Edition != "expanded" || c.Fingerprints.Items[1].Variant != "fan" || c.Game.Sources["openvgdb"].Matches[0].TargetEvidence["region"].Value != "USA" {
				t.Fatal(c.Game)
			}
			b, err := catalogfs.ReadFile(filepath.Join(dir, "_Orbit", "notes.txt"))
			if err != nil || string(b) != "owner notes\n" {
				t.Fatal(string(b), err)
			}
			b, err = os.ReadFile(filepath.Join(dir, "_catalog.yaml"))
			if err != nil || !strings.Contains(string(b), "0001") {
				t.Fatal(string(b), err)
			}
			idle, err := Migrate(ctx, root, "Console", MigrationOptions{})
			if err != nil || !idle.Noop || idle.Native != 1 || idle.Revision != "" {
				t.Fatal(idle, err)
			}
			reverse := func(id, action, want string) string {
				t.Helper()
				e, err := PreviewReverse(ctx, root, id)
				if err != nil || !e.Eligible {
					t.Fatalf("%+v %v", e, err)
				}
				r, err := ApplyReverse(ctx, root, id, action, e.Revision, "cli", false)
				if err != nil || !r.Published || want != migrationDigest(t, dir) {
					t.Fatalf("%+v %v digest %s vs %s", r, err, want, migrationDigest(t, dir))
				}
				return r.ID
			}
			undo := reverse(done.ID, "undo", before)
			reverse(undo, "redo", after)
		})
	}
}

func TestMigrateRejectsDriftAndCancellation(t *testing.T) {
	root, dir := migrationFixture(t, false)
	ctx := t.Context()
	p, err := Migrate(ctx, root, "Console", MigrationOptions{})
	if err != nil || p.Revision == "" {
		t.Fatal(p, err)
	}
	o := MigrationOptions{Apply: true, Revision: p.Revision}
	path := filepath.Join(dir, "_catalog.yaml")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	rewrite := func(s string) {
		migrationWrite(t, path, s)
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
	rewrite(strings.Replace(string(original), "0001", "0002", 1))
	if _, err := Migrate(ctx, root, "Console", o); err == nil {
		t.Fatal("accepted same-stat byte drift")
	}
	rewrite(string(original))
	release, err := catalogedit.Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Migrate(ctx, root, "Console", o)
	release()
	if err == nil {
		t.Fatal("accepted active writer")
	}
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	o.Progress = func(s taskprogress.Snapshot) {
		if s.Stage == "stage" {
			cancel()
		}
	}
	if _, err := Migrate(cancelled, root, "Console", o); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	o.Progress = func(s taskprogress.Snapshot) {
		if s.Stage == "stage" && s.Current == 1 {
			rewrite("delta")
		}
	}
	if _, err := Migrate(ctx, root, "Console", o); err == nil {
		t.Fatal("accepted concurrent external edit")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "delta" {
		t.Fatal("overwrote user changes", err)
	}
	if rows, err := cataloghistory.Inspect(root); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestMigrateBlocksIncompletePlatforms(t *testing.T) {
	for name, data := range map[string]string{
		"held":    "title: Fragment\nreleases: {'Game (Disc A)': {}}\n",
		"mixed":   "schema_version: 2\ntitle: Mixed\neditions: {base: {releases: {us: {}}}}\n",
		"private": "title: Private\npassword: placeholder\nreleases: {us: {}}\n",
		"future":  "schema_version: 3\ntitle: Future\n",
	} {
		t.Run(name, func(t *testing.T) {
			root, dir := migrationFixture(t, false)
			extra := filepath.Join(dir, "Extra")
			if err := os.Mkdir(extra, 0755); err != nil {
				t.Fatal(err)
			}
			migrationWrite(t, filepath.Join(extra, "game.yaml"), data)
			before := migrationDigest(t, dir)
			p, err := Migrate(t.Context(), root, "Console", MigrationOptions{})
			if p.Revision != "" || err == nil && len(p.Holds) == 0 || p.Noop {
				t.Fatal(p, err)
			}
			if _, err = Migrate(t.Context(), root, "Console", MigrationOptions{Apply: true, Revision: "invalid"}); err == nil || migrationDigest(t, dir) != before {
				t.Fatal(err)
			}
		})
	}
}

func TestMigrationSpacePreflight(t *testing.T) {
	for _, n := range []uint64{0, 99, 100} {
		err := checkMigrationSpace("trial", 100, func(string) (uint64, error) { return n, nil })
		if (err == nil) != (n >= 100) {
			t.Fatal(n, err)
		}
	}
	if err := checkMigrationSpace("trial", 1, func(string) (uint64, error) { return 0, os.ErrPermission }); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
}

func TestMigratePendingNeverLooksComplete(t *testing.T) {
	for _, point := range []string{"prepared", "renamed", "published", "sealed"} {
		t.Run(point, func(t *testing.T) {
			root, tx := migrationInverseFixture(t, false)
			tx.abort()
			crashMigration(t, root, point, "")
			p, err := Migrate(t.Context(), root, "Console", MigrationOptions{})
			if err == nil || !strings.Contains(err.Error(), "--recover") || p.Noop || p.Revision != "" {
				t.Fatal(p, err)
			}
			rows, err := HistoryList(t.Context(), root, "", "")
			if err != nil || len(rows) != 1 || rows[0].Eligible {
				t.Fatal(rows, err)
			}
		})
	}
}

func TestMigrateCrossCardDiscs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console")
	writeFoldFile(t, filepath.Join(dir, "Game", "game.yaml"), `title: Voyage
default_release: intro
releases: {intro: {}, shared: {}}
disc_sets:
  red:
    discs:
      - {number: 0, preferred: intro, role: opening, label: I}
      - {number: 1, preferred: shared}
  blue:
    boot: 2
    discs:
      - {number: 1, preferred: shared}
      - {number: 2, card: Supplement, preferred: extra, alternatives: [spare]}
`)
	writeFoldFile(t, filepath.Join(dir, "Supplement", "game.yaml"), "title: Companion\nreleases: {extra: {}, spare: {}}\n")
	writeFoldFile(t, filepath.Join(dir, "Supplement", "fingerprints.yaml"), "items: [{release: extra, file: {name: extra.chd}}]\n")
	before := migrationDigest(t, dir)
	p, err := Migrate(t.Context(), root, "Console", MigrationOptions{})
	if err != nil || p.Converted != 2 || p.Revision == "" {
		t.Fatal(p, err)
	}
	r, err := Migrate(t.Context(), root, "Console", MigrationOptions{Apply: true, Revision: p.Revision})
	if err != nil || !r.Published {
		t.Fatal(r, err)
	}
	cards, err := cm.ReadNativePlatform(dir)
	if err != nil {
		t.Fatal(err)
	}
	base := cards[0].Game.Editions["base"]
	intro := base.Releases["red"].DiscSet.Discs[0]
	slot := base.Releases["blue"].DiscSet.Discs[1]
	if base.DefaultRelease != "red" || intro.Number != 0 || intro.Label != "I" || slot.Card != "Supplement" || slot.Alternatives[0] != "spare" || cards[1].Fingerprints.Items[0].Disc != "extra" || len(cards[1].Game.Editions) != 0 {
		t.Fatal(base, slot, cards[1].Game)
	}
	reverseOnce(t, root, r.ID, "undo")
	if migrationDigest(t, dir) != before {
		t.Fatal("cross-card undo drift")
	}
}
