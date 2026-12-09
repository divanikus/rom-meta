package catalogfold

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
)

func physicalTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		key, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		files[key] = info.Mode().String()
		if !d.IsDir() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files[key] += fmt.Sprintf(" %x", sha256.Sum256(b))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func reverseOnce(t *testing.T, root, id, action string) string {
	t.Helper()
	ctx := t.Context()
	before := physicalTree(t, root)
	e, err := PreviewReverse(ctx, root, id)
	if err != nil || !e.Eligible || e.Revision == "" || e.Action != action || len(e.Files) == 0 {
		t.Fatalf("preview %s: %+v %v", id, e, err)
	}
	if !reflect.DeepEqual(before, physicalTree(t, root)) {
		t.Fatal("preview changed catalog")
	}
	out, err := ApplyReverse(ctx, root, id, action, e.Revision, "cli", false)
	if err != nil || !out.Published || out.ID == id || out.Backup != "" || out.Reverses != id {
		t.Fatal(out, err)
	}
	live := physicalTree(t, root)
	if _, err = ApplyReverse(ctx, root, id, action, e.Revision, "cli", false); err == nil || !strings.Contains(err.Error(), out.ID) {
		t.Fatal("double reversal", err)
	}
	if !reflect.DeepEqual(live, physicalTree(t, root)) {
		t.Fatal("retry changed catalog")
	}
	return out.ID
}

func TestReverseRoundTrip(t *testing.T) {
	for _, kind := range []string{"loose", "packed", "split", "separate", "batch"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			var plan string
			if kind == "split" {
				_, plan = splitFixture(t, root)
			} else {
				webPlanFixture(t, root)
				if kind == "batch" {
					writeFoldGame(t, root, "Console", "Third", "Alien (USA)", "Alien", "20")
					writeFoldGame(t, root, "Console", "Fourth", "Alien (Japan)", "Alien", "20")
				}
				for _, card := range []string{"One", "Two"} {
					file := filepath.Join(dir, card, "game.yaml")
					body := readFoldFile(t, file) + "\ncustom:\n  " + strings.ToLower(card) + ": keep\n"
					if card == "One" {
						body += "disc_sets:\n  Complete:\n    discs:\n      - number: 1\n        preferred: Orbit (USA)\n      - number: 2\n        card: Companion\n        preferred: Companion (USA)\n"
					}
					writeFoldFile(t, file, body)
					writeFoldFile(t, filepath.Join(dir, card, "media", "box-front.launchbox.jpg"), "art "+card)
				}
				writeFoldGame(t, root, "Console", "Companion", "Companion (USA)", "Extra", "88")
			}
			writeFoldGame(t, root, "Console", "Unrelated", "Unrelated (Europe)", "Unrelated", "666")
			if kind == "packed" {
				catalogfstest.Pack(t, dir)
			}
			old := physicalTree(t, dir)
			var id string
			switch kind {
			case "split":
				out, err := Split(SplitOptions{DataRoot: root, Apply: true, History: true, ReviewPlan: plan})
				if err != nil {
					t.Fatal(err)
				}
				id = out.TransactionID
			case "separate":
				p, err := BuildPlan(Options{Platform: "Console", DataRoot: root}, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer p.Close()
				out, err := p.ApplyOperationWithHistory(t.Context(), []Decision{{ID: 0, Revision: p.Groups[0].Revision, Action: "separate"}}, false, "webbatch", true)
				if err != nil {
					t.Fatal(err)
				}
				id = out.TransactionID
			default:
				out, err := Fold(Options{DataRoot: root, Apply: true, History: true})
				if err != nil || out.AppliedGroupCount == 0 || kind == "batch" && out.AppliedGroupCount != 2 {
					t.Fatal(out, err)
				}
				id = out.PlatformResults[0].TransactionID
			}
			if id == "" {
				t.Fatal("no recorded operation")
			}
			file := filepath.Join(dir, "Unrelated", "game.yaml")
			data, err := catalogfs.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := catalogfs.WriteFile(file, append(data, []byte("\nmanual: keep\n")...), 0644); err != nil {
				t.Fatal(err)
			}
			updated := physicalTree(t, dir)
			for key, value := range updated {
				if strings.HasPrefix(key, "Unrelated") {
					old[key] = value
				}
			}
			undo := reverseOnce(t, root, id, "undo")
			if got := physicalTree(t, dir); !reflect.DeepEqual(got, old) {
				t.Fatalf("incorrect undo\n got %v\nwant %v", got, old)
			}
			redo := reverseOnce(t, root, undo, "redo")
			if got := physicalTree(t, dir); !reflect.DeepEqual(got, updated) {
				t.Fatalf("incorrect redo\n got %v\nwant %v", got, updated)
			}
			list, err := HistoryList(t.Context(), root, "console", "")
			if err != nil || len(list) != 3 || list[0].ID != redo || list[0].Reverses != undo || !list[0].Eligible || list[1].Eligible || list[2].Eligible {
				t.Fatal(err, list)
			}
			if _, err := ApplyReverse(t.Context(), root, id, "undo", "stale", "cli", false); err == nil {
				t.Fatal("consumed id became eligible")
			}
		})
	}
}

func TestReverseConflict(t *testing.T) {
	for _, problem := range []string{"edit", "reused", "case alias", "missing media", "corrupt object", "later transaction", "missing companion", "preview revision", "busy", "disabled"} {
		t.Run(problem, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			webPlanFixture(t, root)
			game := filepath.Join(dir, "One", "game.yaml")
			writeFoldGame(t, root, "Console", "Extra", "Extra", "Extra", "99")
			writeFoldFile(t, game, readFoldFile(t, game)+"disc_sets:\n  Set:\n    discs:\n      - number: 1\n        preferred: Orbit (USA)\n      - number: 2\n        card: Extra\n        preferred: Extra\n")
			art := filepath.Join("media", "box-front.launchbox.jpg")
			writeFoldFile(t, filepath.Join(dir, "Two", art), "cover")
			result, err := Fold(Options{DataRoot: root, Apply: true, History: problem != "disabled"})
			if err != nil || result.AppliedGroupCount != 1 {
				t.Fatal(err, result)
			}
			id := result.PlatformResults[0].TransactionID
			e, err := PreviewReverse(t.Context(), root, id)
			if problem == "disabled" {
				if err == nil || e.Eligible {
					t.Fatal("unrecorded operation reversible")
				}
				return
			}
			if err != nil || !e.Eligible {
				t.Fatal(e, err)
			}
			want := ""
			switch problem {
			case "edit":
				writeFoldFile(t, game, "external edit")
				want = "game.yaml"
			case "reused":
				writeFoldFile(t, filepath.Join(dir, "Two", "new"), "extra")
				want = "Two"
			case "case alias":
				writeFoldFile(t, filepath.Join(dir, "two", "new"), "extra")
			case "missing media":
				if err := os.Remove(filepath.Join(dir, "One", art)); err != nil {
					t.Fatal(err)
				}
				want = "box-front"
			case "missing companion":
				if err := os.Remove(filepath.Join(dir, "Extra", "game.yaml")); err != nil {
					t.Fatal(err)
				}
				want = "Extra"
			case "corrupt object":
				entries, _ := filepath.Glob(filepath.Join(root, ".rommeta", "history", "objects", "*", "*"))
				if err := os.WriteFile(entries[0], []byte("damage"), 0600); err != nil {
					t.Fatal(err)
				}
				want = "object"
			case "later transaction":
				writeFoldGame(t, root, "Console", "Three", "Orbit (Europe)", "Orbit", "10")
				next, err := Fold(Options{DataRoot: root, Apply: true, History: true})
				if err != nil || next.AppliedGroupCount != 1 {
					t.Fatal(err, next)
				}
				want = next.PlatformResults[0].TransactionID
			case "preview revision":
				e.Revision = "different"
			case "busy":
				if err := os.Mkdir(filepath.Join(root, ".rommeta", "catalog-write.lock"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			before := physicalTree(t, root)
			if problem != "preview revision" && problem != "busy" {
				p, err := PreviewReverse(t.Context(), root, id)
				if err != nil || p.Eligible || p.Hold == "" || !strings.Contains(p.Hold, want) {
					t.Fatal(problem, p, err)
				}
			}
			out, err := ApplyReverse(t.Context(), root, id, "undo", e.Revision, "cli", false)
			if err == nil || out.Published || !strings.Contains(err.Error(), want) {
				t.Fatal(problem, out, err)
			}
			if !reflect.DeepEqual(before, physicalTree(t, root)) {
				t.Fatal("failed reversal changed catalog")
			}
		})
	}
}

func TestReverseIndependentPlatforms(t *testing.T) {
	root := t.TempDir()
	webPlanFixture(t, root)
	for _, card := range []string{"One", "Two"} {
		writeFoldGame(t, root, "Packed", card, "Release "+card, "Signal", "33")
	}
	packed := filepath.Join(root, "platforms", "Packed")
	catalogfstest.Pack(t, packed)
	old := physicalTree(t, packed)
	res, err := Fold(Options{DataRoot: root, Apply: true, History: true})
	if err != nil || res.AppliedGroupCount != 2 {
		t.Fatal(res, err)
	}
	rows, err := HistoryList(t.Context(), root, "", "two")
	if err != nil || len(rows) != 2 || rows[0].OperationID != rows[1].OperationID || rows[0].ID == rows[1].ID {
		t.Fatal(rows, err)
	}
	active := filepath.Join(root, "platforms", "Console")
	before := physicalTree(t, active)
	rows, err = HistoryList(t.Context(), root, "packed", "One")
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	id := rows[0].ID
	reverseOnce(t, root, id, "undo")
	if !reflect.DeepEqual(before, physicalTree(t, active)) || !reflect.DeepEqual(old, physicalTree(t, packed)) {
		t.Fatal("undo crossed platform boundary")
	}
}

func TestReverseChangedSiblingAfterPreview(t *testing.T) {
	root := t.TempDir()
	webPlanFixture(t, root)
	f := filepath.Join(root, "platforms", "Console", "One", "notes.txt")
	writeFoldFile(t, f, "initial")
	res, err := Fold(Options{DataRoot: root, Apply: true, History: true})
	if err != nil {
		t.Fatal(err)
	}
	id := res.PlatformResults[0].TransactionID
	e, err := PreviewReverse(t.Context(), root, id)
	if err != nil || !e.Eligible {
		t.Fatal(e, err)
	}
	info, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	writeFoldFile(t, f, "changed")
	if err := os.Chtimes(f, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	out, err := ApplyReverse(t.Context(), root, id, "undo", e.Revision, "cli", false)
	if err == nil || out.Published || !strings.Contains(err.Error(), "notes.txt") {
		t.Fatal(out, err)
	}
}

func TestReverseUnrelatedChangeAfterPreview(t *testing.T) {
	root := t.TempDir()
	webPlanFixture(t, root)
	res, err := Fold(Options{DataRoot: root, Apply: true, History: true})
	if err != nil {
		t.Fatal(err)
	}
	id := res.PlatformResults[0].TransactionID
	e, err := PreviewReverse(t.Context(), root, id)
	if err != nil || !e.Eligible {
		t.Fatal(e, err)
	}
	writeFoldGame(t, root, "Console", "New", "New release", "New", "911")
	f := filepath.Join(root, "platforms", "Console", "New")
	before := physicalTree(t, f)
	out, err := ApplyReverse(t.Context(), root, id, "undo", e.Revision, "cli", false)
	if err != nil || !out.Published || !reflect.DeepEqual(before, physicalTree(t, f)) {
		t.Fatal(out, err)
	}
}
