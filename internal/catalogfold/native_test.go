package catalogfold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
)

func TestNativeFoldRequiresWholeBaseCardEvidence(t *testing.T) {
	const input = `schema_version: 2
title: Orbit
editions:
  base:
    releases:
      usa: {}
    sources:
      launchbox:
        matches:
          - targets: [{edition: base, release: usa}]
            database_id: "10"
`
	for name, data := range map[string]string{
		"single":         input,
		"second release": strings.Replace(input, "usa: {}", "usa: {}\n      eu: {}", 1),
		"second edition": input + "  plus: {releases: {jp: {}}}\n",
		"other target":   strings.Replace(input, "release: usa", "release: other", 1),
		"named edition":  strings.Replace(input, "  base:", "  base:\n    title: Special", 1),
		"variant":        input + "variants: {mod: {kind: hack}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			card, err := parseGameYAML([]byte(data))
			if err != nil || (len(card.Evidence) == 1) != (name == "single") || len(card.Evidence) > 1 {
				t.Fatalf("unexpected evidence %v: %v", card.Evidence, err)
			}
		})
	}
}

func nativeFixture(t *testing.T, packed bool) (string, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console")
	writeFoldFile(t, filepath.Join(dir, "_platform.yaml"), "schema_version: 2\nname: Console\n")
	for _, row := range []struct{ folder, edition, key string }{{"One", "base", "USA"}, {"Two", "plus", "Japan"}} {
		data := fmt.Sprintf(`schema_version: 2
title: Orbit
default_edition: %s
editions:
  %s:
    default_release: %s
    releases:
      %s:
        title: Orbit
        regions: [%s]
sources:
  launchbox:
    matches:
      - database_id: "10"
        title: Orbit
`, row.edition, row.edition, row.key, row.key, row.key)
		fp := fmt.Sprintf("schema_version: 2\nitems:\n  - {edition: %s, release: %s, file: {name: '%s.bin'}}\n", row.edition, row.key, row.key)
		if row.folder == "Two" {
			data += "owner_note: keep\nvariants:\n  Fan: {kind: translation, based_on: {edition: plus, release: Japan}}\n"
			fp += "  - {variant: Fan, file: {name: fan.bin}}\n"
			writeFoldFile(t, filepath.Join(dir, row.folder, "media", "Fan", "box-front.manual.jpg"), "cover")
			writeFoldFile(t, filepath.Join(dir, row.folder, "media", "plus", "box-front.manual.jpg"), "edition cover")
		}
		writeFoldFile(t, filepath.Join(dir, row.folder, "game.yaml"), data)
		writeFoldFile(t, filepath.Join(dir, row.folder, "fingerprints.yaml"), fp)
	}
	if packed {
		catalogfstest.Pack(t, dir)
	}
	return root, dir
}

func reverseNative(t *testing.T, root, id string) string {
	t.Helper()
	e, err := PreviewReverse(t.Context(), root, id)
	if err != nil || !e.Eligible {
		t.Fatalf("preview %+v %v", e, err)
	}
	r, err := ApplyReverse(t.Context(), root, id, e.Action, e.Revision, "cli", false)
	if err != nil || !r.Published {
		t.Fatalf("apply %+v %v", r, err)
	}
	return r.ID
}

func TestNativeFoldProviderCheckTime(t *testing.T) {
	const early = "2026-01-03T11:00:00+02:00"
	const late = "2026-01-03T09:00:00.5Z"
	for _, tc := range []struct{ name, provider, left, right, reason, conflict string }{
		{"newer incoming", "igdb", early, late, "same", ""},
		{"newer survivor", "openvgdb", late, early, "same", ""},
		{"invalid timestamp", "igdb", "unknown", late, "same", "checked_at"},
		{"different provider reason", "igdb", early, late, "different", "reason"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			for i, row := range []struct{ folder, checked, reason string }{
				{"One", tc.left, "same"}, {"Two", tc.right, tc.reason},
			} {
				game := fmt.Sprintf(`schema_version: 2
title: Orbit
editions:
  base:
    releases:
      release%d:
        title: Orbit
    sources:
      %s: {status: not_found, checked_at: %q, reason: %q}
sources:
  launchbox:
    matches:
      - database_id: "10"
        title: Orbit
`, i, tc.provider, row.checked, row.reason)
				writeFoldFile(t, filepath.Join(dir, row.folder, "game.yaml"), game)
			}
			opts := Options{DataRoot: root, Platform: "Console"}
			plan, err := Fold(opts)
			if err != nil || len(plan.Groups) != 1 {
				t.Fatal(plan, err)
			}
			hold := plan.Groups[0].HoldReason
			if tc.conflict != "" {
				want := "editions.base.sources." + tc.provider + "." + tc.conflict
				if !strings.HasSuffix(hold, want) || strings.Contains(hold, ",") {
					t.Fatalf("hold = %q, want only %s", hold, want)
				}
				return
			}
			if hold != "" {
				t.Fatal(hold)
			}
			opts.Apply = true
			result, err := Fold(opts)
			if err != nil || result.AppliedGroupCount != 1 {
				t.Fatal(result, err)
			}
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 1 {
				t.Fatal(cards, err)
			}
			edition := cards[0].Game.Editions["base"]
			fields := edition.Sources[tc.provider].Extra
			if fields["checked_at"].Value != late || fields["status"].Value != "not_found" || fields["reason"].Value != "same" || len(edition.Releases) != 2 {
				t.Fatalf("merged provider fields = %v, releases = %v", fields, edition.Releases)
			}
		})
	}
}

func TestNativeFoldAndSeparate(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint(packed), func(t *testing.T) {
			root, dir := nativeFixture(t, packed)
			opts := Options{DataRoot: root, Platform: "Console", History: true}
			plan, err := BuildPlan(opts, nil)
			if err != nil || len(plan.Groups) != 1 {
				t.Fatal(err, plan)
			}
			defer plan.Close()
			if plan.Groups[0].Status != "ready" {
				t.Fatalf("blocked %+v", plan.Groups[0])
			}
			op, err := plan.ApplyOperationWithHistory(t.Context(), []Decision{{ID: 0, Revision: plan.Groups[0].Revision, Action: "separate"}}, false, "batch", true)
			if err != nil || op.KeptSeparate != 1 {
				t.Fatal(op, err)
			}
			if check, err := Fold(opts); err != nil || len(check.Groups) != 0 {
				t.Fatal(check, err)
			}
			reverseNative(t, root, op.TransactionID)
			preview, err := Fold(opts)
			if err != nil || len(preview.Groups) != 1 || preview.Groups[0].HoldReason != "" {
				t.Fatal(err, preview)
			}
			opts.Apply = true
			result, err := Fold(opts)
			if err != nil || result.AppliedGroupCount != 1 {
				t.Fatal(result, err)
			}
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 1 {
				t.Fatal(cards, err)
			}
			c := cards[0]
			if len(c.Game.Editions) != 2 || c.Game.Variants["Fan"].BasedOn.Edition != "plus" || len(c.Fingerprints.Items) != 3 || c.Game.Extra["owner_note"].Value != "keep" || len(c.Game.Sources["launchbox"].Matches) != 2 {
				t.Fatal(c.Game)
			}
			data, err := catalogfs.ReadFile(filepath.Join(dir, c.Folder, "media", "Fan", "box-front.manual.jpg"))
			if err != nil || string(data) != "cover" {
				t.Fatal(string(data), err)
			}
			data, err = catalogfs.ReadFile(filepath.Join(dir, c.Folder, "media", "plus", "box-front.manual.jpg"))
			if err != nil || string(data) != "edition cover" {
				t.Fatal(string(data), err)
			}
			undo := reverseNative(t, root, result.PlatformResults[0].TransactionID)
			if cards, e := cm.ReadNativePlatform(dir); e != nil || len(cards) != 2 {
				t.Fatal(cards, e)
			}
			reverseNative(t, root, undo)
			if cards, e := cm.ReadNativePlatform(dir); e != nil || len(cards) != 1 {
				t.Fatal(cards, e)
			}
		})
	}
}

func TestNativeMutationGuardsGraph(t *testing.T) {
	root, dir := nativeFixture(t, false)
	target := filepath.Join(dir, "One", "game.yaml")
	before := readFoldFile(t, target)
	write := func(name string) func(string) error {
		return func(stage string) error {
			return os.WriteFile(filepath.Join(stage, "platforms", "Console", "One", "game.yaml"), []byte(strings.Replace(before, "title: Orbit", "title: "+name, 1)), 0644)
		}
	}
	if _, err := NativeMutation(t.Context(), root, "Console", "web", "raw", true, true, write("Bad\ndefault_edition: typo")); err == nil {
		t.Fatal("invalid graph admitted")
	}
	if readFoldFile(t, target) != before {
		t.Fatal("leaked rejected bytes")
	}
	r, err := RecordMutation(t.Context(), root, "Console", "web", "edit", write("Revised"))
	if err != nil || !r.Published {
		t.Fatal(r, err)
	}
	if catalogedit.Hash([]byte(readFoldFile(t, target))) == catalogedit.Hash([]byte(before)) {
		t.Fatal("edit missing")
	}
	reverseNative(t, root, r.ID)
	if readFoldFile(t, target) != before {
		t.Fatal("undo changed bytes")
	}
}

func TestNativeSplitTargets(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint(packed), func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			game := `schema_version: 2
title: Orbit
default_edition: base
editions:
  base:
    releases: {USA: {}}
  plus:
    releases:
      USA:
        disc_set:
          discs:
            - {number: 0, label: A, disc: first}
            - {number: 1, label: B, disc: second}
discs:
  first: {}
  second: {}
variants:
  Fan: {kind: translation, based_on: {edition: plus, release: USA}}
  Mod: {kind: mod, based_on: {variant: Fan}}
sources:
  launchbox:
    matches:
      - title: Orbit
        targets: [{edition: base}, {variant: Mod}, {disc: first}]
`
			fp := `schema_version: 2
items:
  - {edition: base, release: USA, file: {name: orbit.bin}}
  - {disc: second, file: {name: second.bin}}
  - {variant: Mod, file: {name: fan.bin}}
`
			writeFoldFile(t, filepath.Join(dir, "Orbit", "game.yaml"), game)
			writeFoldFile(t, filepath.Join(dir, "Orbit", "fingerprints.yaml"), fp)
			if packed {
				catalogfstest.Pack(t, dir)
			}
			plan := SplitPlan{Version: 1, Platform: "Console", Groups: []SplitGroup{{Folder: "Orbit", GameSHA256: catalogedit.Hash([]byte(game)), FingerprintsSHA256: catalogedit.Hash([]byte(fp)), Reason: "separate games", Parts: []SplitPart{
				{Folder: "Orbit", Title: "Orbit", ContentKey: "base-key", Releases: []string{"USA"}},
				{Folder: "Plus", Title: "Orbit Plus", ContentKey: "plus-key", Editions: []string{"plus"}},
			}}}}
			opts := SplitOptions{DataRoot: root, ReviewPlan: writeSplitFixture(t, root, plan)}
			if _, err := Split(opts); err == nil || !strings.Contains(err.Error(), "ambiguous") {
				t.Fatal(err)
			}
			plan.Groups[0].Parts[0].Releases = nil
			plan.Groups[0].Parts[0].Targets = []SplitRelease{{"base", "USA"}}
			opts.ReviewPlan = writeSplitFixture(t, root, plan)
			if p, err := Split(opts); err != nil || p.Releases != 2 || p.HistoryCost != nil {
				t.Fatal(err, p)
			}
			opts.Apply, opts.History = true, true
			res, err := Split(opts)
			if err != nil {
				t.Fatal(err)
			}
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 2 {
				t.Fatal(err, cards)
			}
			for _, c := range cards {
				if c.Folder == "Plus" {
					if len(c.Game.Discs) != 2 || len(c.Game.Variants) != 2 || len(c.Fingerprints.Items) != 2 || len(c.Game.Sources["launchbox"].Matches[0].Targets) != 2 {
						t.Fatal(c)
					}
				} else if len(c.Game.Editions) != 1 || len(c.Game.Sources["launchbox"].Matches[0].Targets) != 1 || len(c.Fingerprints.Items) != 1 {
					t.Fatal(c)
				}
			}
			undo := reverseNative(t, root, res.TransactionID)
			restored, err := catalogfs.ReadFile(filepath.Join(dir, "Orbit", "game.yaml"))
			if err != nil || string(restored) != game {
				t.Fatal(err, string(restored))
			}
			reverseNative(t, root, undo)
			if cards, err = cm.ReadNativePlatform(dir); err != nil || len(cards) != 2 {
				t.Fatal(cards, err)
			}
		})
	}
}

func TestNativeFoldSharedSingleDisc(t *testing.T) {
	for _, mode := range []string{"direct", "single", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			for _, ed := range []string{"base", "boxed"} {
				slots := "{number: 1, disc: game}"
				discs := "game: {}"
				digest := strings.Repeat("a", 40)
				if ed == "boxed" {
					slots += ", {number: 2, disc: installer}"
					discs += ", installer: {}"
					if mode == "conflict" {
						digest = strings.Repeat("b", 40)
					}
				}
				doc := fmt.Sprintf(`schema_version: 2
title: Orbit
editions:
  %s:
    releases:
      game:
        disc_set:
          discs: [%s]
discs: {%s}
sources:
  launchbox:
    matches:
      - database_id: "10"
        title: Orbit
`, ed, slots, discs)
				fp := fmt.Sprintf("schema_version: 2\nitems:\n  - {disc: game, file: {name: game.iso, size: 125, sha1: '%s'}}\n", digest)
				if ed == "boxed" {
					fp += "  - {disc: installer, file: {name: setup.iso}}\n"
				}
				if mode == "direct" && ed == "base" {
					doc = strings.Replace(doc, "        disc_set:\n          discs: ["+slots+"]\ndiscs: {game: {}}", "        title: Original", 1)
					fp = strings.Replace(fp, "disc: game", "edition: base, release: game", 1)
				}
				writeFoldFile(t, filepath.Join(dir, ed, "game.yaml"), doc)
				writeFoldFile(t, filepath.Join(dir, ed, "fingerprints.yaml"), fp)
			}
			opts := Options{DataRoot: root, Platform: "Console", History: true, Apply: true}
			result, err := Fold(opts)
			if mode == "conflict" {
				if err == nil && (len(result.Groups) != 1 || result.Groups[0].HoldReason == "" || result.AppliedGroupCount != 0) {
					t.Fatal(result)
				}
				if cards, e := cm.ReadNativePlatform(dir); e != nil || len(cards) != 2 {
					t.Fatal(cards, e)
				}
				return
			}
			if err != nil || result.AppliedGroupCount != 1 {
				t.Fatal(err, result)
			}
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 1 {
				t.Fatal(cards, err)
			}
			c := cards[0]
			if len(c.Fingerprints.Items) != 2 || len(c.Game.Discs) != 2 || len(c.Game.Editions) != 2 || len(c.Game.Editions["base"].Releases["game"].DiscSet.Discs) != 1 || len(c.Game.Editions["boxed"].Releases["game"].DiscSet.Discs) != 2 {
				t.Fatal(c.Game)
			}
			undo := reverseNative(t, root, result.PlatformResults[0].TransactionID)
			if cards, err = cm.ReadNativePlatform(dir); err != nil || len(cards) != 2 {
				t.Fatal(cards, err)
			}
			reverseNative(t, root, undo)
			if cards, err = cm.ReadNativePlatform(dir); err != nil || len(cards) != 1 || len(cards[0].Fingerprints.Items) != 2 {
				t.Fatal(cards, err)
			}
		})
	}
}

func TestNativeFoldPreservesScopedEvidenceAndCompanions(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console")
	for _, row := range []struct{ folder, release, disc, second string }{{"One", "US", "A", "{number: 1, card: Two, disc: B}"}, {"Two", "JP", "B", "{number: 1, card: One, disc: A}"}, {"Observer", "EU", "C", "{number: 1, card: Two, disc: B}"}} {
		game := fmt.Sprintf(`schema_version: 2
title: Orbit
editions:
  base:
    releases:
      %s:
        disc_set:
          discs:
            - {number: 0, disc: %s}
            - %s
    sources:
      igdb:
        matches:
          - title: Orbit
            original: %s
discs:
  %s: {}
`, row.release, row.disc, row.second, row.release, row.disc)
		if row.folder != "Observer" {
			game += "sources:\n  launchbox:\n    matches:\n      - database_id: '10'\n        title: Orbit\n"
		}
		writeFoldFile(t, filepath.Join(dir, row.folder, "game.yaml"), game)
	}
	result, err := Fold(Options{DataRoot: root, Platform: "Console", History: true, Apply: true})
	if err != nil || result.AppliedGroupCount != 1 {
		t.Fatal(err, result)
	}
	cards, err := cm.ReadNativePlatform(dir)
	if err != nil || len(cards) != 2 {
		t.Fatal(cards, err)
	}
	for _, c := range cards {
		if c.Folder == "Observer" {
			continue
		}
		ed := c.Game.Editions["base"]
		if len(ed.Releases) != 2 || len(ed.Sources["igdb"].Matches) != 2 {
			t.Fatal(ed)
		}
		for _, m := range ed.Sources["igdb"].Matches {
			if len(m.Targets) != 1 || m.Targets[0].Release != m.Extra["original"].Value {
				t.Fatal(m)
			}
		}
		for _, r := range ed.Releases {
			if r.DiscSet.Discs[1].Card != "" {
				t.Fatal(r.DiscSet)
			}
		}
	}
	reverseNative(t, root, result.PlatformResults[0].TransactionID)
	if cards, err = cm.ReadNativePlatform(dir); err != nil || len(cards) != 3 {
		t.Fatal(cards, err)
	}
}
