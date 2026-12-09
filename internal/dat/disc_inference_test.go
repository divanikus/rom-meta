package dat

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogchanges"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/catalogyaml"
)

func numberedDAT(t *testing.T, revision string, names ...string) string {
	t.Helper()
	var data strings.Builder
	fmt.Fprintf(&data, "<datafile><header><name>3DO Interactive Multiplayer</name><author>Redump</author><version>%s</version></header>", revision)
	for i, name := range names {
		fmt.Fprintf(&data, "<game name=%q><rom name=%q size=%q crc=%q/></game>", name, name+".bin", fmt.Sprint(i+1), fmt.Sprintf("%08x", i+1))
	}
	data.WriteString("</datafile>")
	return writeTempDAT(t, "optical.dat", data.String())
}

func TestDATDiscSetInferenceAndRepeat(t *testing.T) {
	root := t.TempDir()
	input := numberedDAT(t, "2026-11-09",
		"Orbit VII (USA) (Disc 1)", "Orbit VII (USA) (Disc 2)", "Orbit VII (USA) (Disc 3)",
		"Orbit VII (France) (Disc 01)", "Orbit VII (France) (Disc 02)",
		"Orbit VII (Germany) (Disk I)", "Orbit VII (Germany) (Disk II)",
		"Cipher (Disc A)", "Cipher (Disc B)", "Opening (Disc 0)", "Opening (Disc 1)",
		"Total (Disc 1 of 3)", "Total (Disc 2 of 3)", "Total (Disc 3 of 3)",
		"Gap (Disc 1 of 3)", "Gap (Disc 3 of 3)", "Short (Disc 1 of 3)", "Short (Disc 2 of 3)",
		"Clash (Disc 1 of 2)", "Clash (Disc 2 of 3)",
		"Duplicate (Disc 1)", "Duplicate (Disc 01)", "Duplicate (Disc 2)",
		"Mixed (Disc 1)", "Mixed (Disc II)",
		"Master (Disc 1) (1M)", "Master (Disc 2) (6M)",
		"Garden (USA) (Rev A) (Disc 1)", "Garden (USA) (Disc 2) (Extra)",
		"Night (Demo) (Disc 1)", "Night (Demo) (Disc 2)",
		"Weekly Vol. 1", "Weekly Vol. 2", "Star VII (Track 1)", "Star VII (Track 2)")
	options := ImportOptions{DataRoot: root}
	preview, err := Import(input, options)
	if err != nil {
		t.Fatal(err)
	}
	if preview.DiscSets.Added != 6 || preview.DiscSets.Held != 10 || preview.DiscSets.Skipped != 4 {
		t.Fatalf("unexpected decisions: %+v", preview.DiscSets)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("preview wrote files: %v %v", entries, err)
	}
	for _, reason := range []string{"missing disc slots 2", "missing disc slots 3", "inconsistent declared disc totals", "multiple releases for slot 1", "mixed or unsupported", "Disc role"} {
		if !slices.ContainsFunc(preview.DiscSets.Entries, func(entry DiscSetDecision) bool { return strings.Contains(entry.Reason, reason) }) {
			t.Errorf("no review item for %q", reason)
		}
	}
	options.Apply = true
	applied, err := Import(input, options)
	if err != nil || !reflect.DeepEqual(preview.DiscSets, applied.DiscSets) {
		t.Fatalf("apply diverged from preview: %v %+v", err, applied.DiscSets)
	}
	card := filepath.Join(applied.PlatformPath, "Orbit VII", "game.yaml")
	data := readText(t, card)
	doc, err := catalogyaml.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	sets, err := catalogyaml.DiscSets(doc.Root())
	if err != nil || len(sets) != 3 || sets[0].Discs[0].Preferred != "Orbit VII (France) (Disc 01)" || sets[1].Discs[1].Preferred != "Orbit VII (Germany) (Disk II)" || len(sets[2].Discs) != 3 {
		t.Fatalf("exact ordered regional members lost: %+v %v", sets, err)
	}
	if err := os.Mkdir(filepath.Join(root, "config"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config", "sources.yaml"), []byte("{}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	batch := catalogchanges.Begin(func(_, _ string) error { t.Error("repeated import refreshed the index"); return nil })
	repeat, err := Import(input, options)
	if err := batch.Finish(); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, filepath.Join(root, catalogchanges.RevisionFile))
	if err != nil || repeat.DiscSets.Added != 0 || repeat.DiscSets.Unchanged != 6 || repeat.WrittenFileCount != 0 || readText(t, card) != data {
		t.Fatalf("repeat changed catalog: %v %+v", err, repeat)
	}
	if !slices.ContainsFunc(repeat.DiscSets.Entries, func(entry DiscSetDecision) bool { return entry.Reason == "Previously inferred declaration preserved" }) {
		t.Fatalf("generated provenance failed to round-trip: %+v", repeat.DiscSets)
	}
}

func TestDiscSetRefreshPreservesManualAndEditedDeclarations(t *testing.T) {
	root := t.TempDir()
	const first = "Harbor (USA) (Disc 1)"
	const second = "Harbor (USA) (Disc 2)"
	const third = "Harbor (USA) (Disc 3)"
	initial, err := Import(numberedDAT(t, "1", first, second), ImportOptions{DataRoot: root, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(initial.PlatformPath, "Harbor", "game.yaml")
	data := strings.Replace(readText(t, card), "    inference:", "    note: Owner changed this declaration\n    inference:", 1)
	data += `
  Owner archive:
    note: custom fields stay
    discs:
      - {number: 0, preferred: Harbor (USA) (Disc 1)}
      - {number: 1, preferred: Harbor (USA) (Disc 2), card: Companion}
`
	if err := os.WriteFile(card, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	companion := filepath.Join(initial.PlatformPath, "Companion")
	if err := os.Mkdir(companion, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(companion, "game.yaml"), []byte("title: Companion\nreleases:\n  "+second+": {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	partial := numberedDAT(t, "2", first, third)
	refreshed, err := Import(partial, ImportOptions{DataRoot: root, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.DiscSets.Added != 0 || refreshed.DiscSets.Unchanged != 2 ||
		!slices.ContainsFunc(refreshed.DiscSets.Entries, func(x DiscSetDecision) bool { return strings.Contains(x.Reason, "Current DAT omits known members") }) ||
		!slices.ContainsFunc(refreshed.DiscSets.Entries, func(x DiscSetDecision) bool { return strings.Contains(x.Reason, "Edited or unrecognized") }) {
		t.Fatalf("owner set or missing evidence ignored: %+v", refreshed.DiscSets)
	}
	actual := readText(t, card)
	for _, fragment := range []string{"note: Owner changed this declaration", "note: custom fields stay", "card: Companion", second, third} {
		if !strings.Contains(actual, fragment) {
			t.Errorf("lost %s\n%s", fragment, actual)
		}
	}
}

func TestIncrementalDATUsesHigherKnownDisc(t *testing.T) {
	root := t.TempDir()
	const first, second, third = "Comet (Disc 1)", "Comet (Disc 2)", "Comet (Disc 3)"
	initial, err := Import(numberedDAT(t, "1", third), ImportOptions{DataRoot: root, Apply: true})
	if err != nil || initial.DiscSets.Added != 0 {
		t.Fatal(initial, err)
	}
	planned, err := Import(numberedDAT(t, "2", first, second), ImportOptions{DataRoot: root})
	if err != nil || planned.DiscSets.Added != 1 {
		t.Fatal(planned, err)
	}
	set := planned.DiscSets.Entries[0]
	if len(set.Members) != 3 || set.Members[2].Release != third || !strings.Contains(set.Reason, "retained from earlier DATs") {
		t.Fatalf("generated prefix from incomplete input: %+v", set)
	}
}

func TestBackfillDiscSetsPackedAndManyCards(t *testing.T) {
	root := t.TempDir()
	platform := filepath.Join(root, "platforms", "Optical")
	if err := os.MkdirAll(platform, 0755); err != nil {
		t.Fatal(err)
	}
	put := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(platform, "_platform.yaml"), "authority: {source: redump}\n")
	for i := range 240 {
		name := fmt.Sprintf("Catalog adventure %03d", i)
		card := filepath.Join(platform, name)
		if err := os.Mkdir(card, 0755); err != nil {
			t.Fatal(err)
		}
		put(filepath.Join(card, "game.yaml"), fmt.Sprintf("title: %s\nreleases:\n  One: {authority: {source: redump, entry_name: %s (Disc 1)}}\n  Two: {authority: {source: redump, entry_name: %s (Disc 2)}}\n", name, name, name))
	}
	catalogfstest.Pack(t, platform)
	unsupported := filepath.Join(root, "platforms", "Cartridges")
	if err := os.Mkdir(unsupported, 0755); err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(unsupported, "_platform.yaml"), "authority: {source: no-intro}\n")
	path := filepath.Join(platform, "Catalog adventure 000", "game.yaml")
	before, err := catalogfs.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	run := func(apply bool) DiscSetReport {
		t.Helper()
		reports := map[string]DiscSetReport{}
		err := BackfillDiscSets(root, "", apply, func(name string, report DiscSetReport) { reports[name] = report })
		if err != nil || reports["Cartridges"].Scope == "" {
			t.Fatalf("backfill: %v %+v", err, reports)
		}
		return reports["Optical"]
	}
	preview := run(false)
	readOnly, err := catalogfs.ReadFile(path)
	if err != nil || string(readOnly) != string(before) || preview.Added != 240 {
		t.Fatalf("preview: err=%v additions=%d", err, preview.Added)
	}
	if applied := run(true); !reflect.DeepEqual(applied, preview) {
		t.Fatalf("apply differs: added=%d", applied.Added)
	}
	after, err := catalogfs.ReadFile(path)
	if err != nil || !strings.Contains(string(after), "authority-disc-number-v1") {
		t.Fatalf("packed declaration missing: %v %s", err, after)
	}
	if repeated := run(true); repeated.Added != 0 || repeated.Unchanged != 240 {
		t.Fatalf("repeat: %+v", repeated)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("packed card leaked unpacked YAML: %v", err)
	}
}
