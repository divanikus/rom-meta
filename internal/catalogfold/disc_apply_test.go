package catalogfold

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/discreview"
)

const editOrbitGame = `schema_version: 2
title: Orbit
editions: {}
discs:
  Orbit (Disc 1) (Install):
    hold: disc fragment without an accepted set
    regions: [USA]
    authority: {source: redump, entry_name: Orbit (Disc 1) (Install), serial: G1}
  Orbit (Disc 2) (Play):
    hold: disc fragment without an accepted set
    regions: [USA]
    authority: {source: redump, entry_name: Orbit (Disc 2) (Play), serial: G2}
migration_review:
  source: deferred-discs-v1
  reasons:
    - 'entry "Orbit (Disc 1) (Install)": disc fragment without an accepted set'
    - 'entry "Orbit (Disc 2) (Play)": disc fragment without an accepted set'
    - 'default_release: "Orbit (Disc 1) (Install)" has no playable release'
  default_release: Orbit (Disc 1) (Install)
sources:
  provider:
    matches: [{targets: [{disc: Orbit (Disc 1) (Install)}]}]
variants:
  translation: {kind: translation, based_on: {disc: Orbit (Disc 2) (Play)}}
`

const editOrbitFP = `# preserve register formatting
schema_version: 2
items:
  - disc: Orbit (Disc 1) (Install)
    file: {name: One.bin, size: 31, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
  - disc: Orbit (Disc 2) (Play)
    file: {name: Two.bin, size: 32, sha1: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb}
`

func TestEditDiscsNativeRoundTrip(t *testing.T) {
	for _, layout := range []string{"loose", "packed"} {
		t.Run(layout, func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			writeFoldFile(t, filepath.Join(dir, "_platform.yaml"), "schema_version: 2\nname: Console\n")
			writeFoldFile(t, filepath.Join(dir, "Orbit", "game.yaml"), editOrbitGame)
			writeFoldFile(t, filepath.Join(dir, "Orbit", "fingerprints.yaml"), editOrbitFP)
			writeFoldFile(t, filepath.Join(dir, "Orbit", "media", "box-front.manual.jpg"), "original cover")
			writeFoldFile(t, filepath.Join(dir, "Other", "game.yaml"), "schema_version: 2\ntitle: Other\neditions: {base: {releases: {retail: {}}}}\n")
			if layout == "packed" {
				catalogfstest.Pack(t, dir)
			}
			before := migrationDigest(t, dir)
			report, err := discreview.Plan(root, []string{"Console"}, "", nil)
			if err != nil || report.Counts["candidate"] != 1 {
				t.Fatal(report, err)
			}
			form, err := discreview.Template(report)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "decisions.yaml")
			migrationWrite(t, path, string(form))
			if _, err := EditDiscs(ctx, root, "Console", path, "", false); err == nil {
				t.Fatal("pending row accepted")
			}
			confirmed := strings.Replace(string(form), "confirmed: false", "confirmed: true", 1)
			migrationWrite(t, path, confirmed)
			preview, err := EditDiscs(ctx, root, "Console", path, "", false)
			if err != nil || preview.Published || preview.Revision == "" || preview.Sets != 1 || preview.Volumes != 0 || !slices.Equal(preview.Cards, []string{"Orbit"}) || migrationDigest(t, dir) != before {
				t.Fatal(preview, err)
			}
			migrationWrite(t, path, confirmed+"# changed after preview\n")
			if _, err := EditDiscs(ctx, root, "Console", path, preview.Revision, true); err == nil || !strings.Contains(err.Error(), "stale") || migrationDigest(t, dir) != before {
				t.Fatal("stale form", err)
			}
			migrationWrite(t, path, confirmed)
			done, err := EditDiscs(ctx, root, "Console", path, preview.Revision, true)
			if err != nil || !done.Published || done.ID == "" || done.Revision != preview.Revision {
				t.Fatal(done, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			after := migrationDigest(t, dir)
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 2 || after == before {
				t.Fatal(cards, err)
			}
			c := cards[0]
			_, fp := c.OriginalDocuments()
			if c.Folder != "Orbit" || c.HasDeferredDiscs() || !bytes.Equal(fp, []byte(editOrbitFP)) || c.Game.Editions["base"].DefaultRelease != "Orbit" {
				t.Fatal(c.Game)
			}
			set := c.Game.Editions["base"].Releases["Orbit"].DiscSet
			if set == nil || len(set.Discs) != 2 || set.Discs[0].Role != "install" || set.Discs[1].Role != "play" || set.Boot != nil {
				t.Fatal(set)
			}
			undo := reverseOnce(t, root, done.ID, "undo")
			if migrationDigest(t, dir) != before {
				t.Fatal("inexact undo")
			}
			reverseOnce(t, root, undo, "redo")
			if migrationDigest(t, dir) != after {
				t.Fatal("inexact redo")
			}
		})
	}
}
