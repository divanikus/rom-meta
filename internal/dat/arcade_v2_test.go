package dat

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalog"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

func TestNativeArcadeImportAndRefresh(t *testing.T) {
	input, classes := arcadeFixture(t)
	root := filepath.Join(t.TempDir(), "catalog")
	opts := ArcadeOptions{ImportOptions: ImportOptions{DataRoot: root}, ClassificationPath: classes, Fold: true, Sets: []string{"sf2ua", "kinst"}}
	preview, err := ImportArcade(input, opts)
	if err != nil || preview.Schema != 2 || preview.Applied || preview.Bindings["sf2ua"].Edition != "base" {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("preview published the proposed platform")
	}
	opts.Apply = true
	initial, err := ImportArcade(input, opts)
	if err != nil || !initial.Applied || initial.Bindings["sf2ua"] != preview.Bindings["sf2ua"] {
		t.Fatalf("initial = %+v, %v", initial, err)
	}
	clone := initial.Bindings["sf2ua"]
	cloneFolder := filepath.Join(root, "platforms", clone.Platform, clone.Game)
	disk := initial.Bindings["kinst"]
	diskCard := readArcadeCard(t, filepath.Join(root, "platforms", disk.Platform, disk.Game))
	if len(diskCard.Fingerprints.Items) != 1 {
		t.Fatalf("CHD components = %+v", diskCard.Fingerprints.Items)
	}
	chd := diskCard.Fingerprints.Items[0]
	file := chd.Extra["file"]
	if chd.Edition != "base" || chd.Release != "kinst" || catalogyaml.Scalar(catalogyaml.Value(&file, "kind")) != "chd-disk" {
		t.Fatalf("CHD component = %+v", chd)
	}
	card := readArcadeCard(t, cloneFolder)
	card.Game.Title = "Curated World Warrior"
	edition := card.Game.Editions["base"]
	edition.DefaultRelease = ""
	edition.Releases["sf2ua"].Title = "Curated USA release"
	card.Game.Editions = map[string]*cm.Edition{"reviewed": edition}
	card.Game.DefaultEdition = "reviewed"
	card.Game.Extra["owner_note"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "Keep me"}
	card.Fingerprints.Items[0].Edition = "reviewed"
	writeArcadeCard(t, cloneFolder, card)
	mediaPath := filepath.Join(cloneFolder, "artwork.png")
	if err := os.WriteFile(mediaPath, []byte("owner media"), 0644); err != nil {
		t.Fatal(err)
	}
	oldBindingPath := filepath.Join(root, "bindings", "romsets", "mame", initial.Snapshot, "catalog.yaml")
	accepted, err := readArcadeBindings(oldBindingPath)
	if err != nil {
		t.Fatal(err)
	}
	clone.Edition = ""
	accepted["sf2ua"] = clone // Pre-v2 bindings are not rewritten by migration.
	legacyBinding := arcadeYAML(map[string]any{"sets": accepted})
	if err := os.WriteFile(oldBindingPath, []byte(legacyBinding), 0644); err != nil {
		t.Fatal(err)
	}

	revised := reviseArcadeFixture(t, input)
	opts.Sets = []string{"sf2", "sf2ua"}
	refreshed, err := ImportArcade(revised, opts)
	if err != nil || refreshed.Snapshot == initial.Snapshot || !refreshed.Applied {
		t.Fatalf("refresh = %+v, %v", refreshed, err)
	}
	for _, set := range opts.Sets {
		if b := refreshed.Bindings[set]; b.Game != clone.Game || b.Edition != "reviewed" || b.Release != set {
			t.Fatalf("%s binding = %+v", set, b)
		}
	}
	card = readArcadeCard(t, cloneFolder)
	selectedEdition, defaultRelease, ok := card.Default()
	if !ok || selectedEdition != "reviewed" || defaultRelease != "sf2ua" ||
		card.Game.Title != "Curated World Warrior" || card.Game.Extra["owner_note"].Value != "Keep me" ||
		card.Game.Editions["reviewed"].Releases["sf2ua"].Title != "Curated USA release" {
		t.Fatalf("curated card = %+v, default %s/%s", card.Game, selectedEdition, defaultRelease)
	}
	current := card.Game.Editions["reviewed"].Releases["sf2ua"]
	if current.MAME.Extra["snapshot"].Value != refreshed.Snapshot || len(card.Fingerprints.Items) != 3 {
		t.Fatalf("refresh lost old or new snapshot evidence: %+v %+v", current.MAME, card.Fingerprints.Items)
	}
	for _, f := range card.Fingerprints.Items {
		if f.Edition != "reviewed" {
			t.Fatal(f)
		}
	}
	opts.Sets = []string{"sf2ua"}
	if _, err := ImportArcade(input, opts); err != nil {
		t.Fatalf("repeat with pre-v2 binding alongside qualified binding: %v", err)
	}
	opts.Sets = []string{"sf2", "sf2ua"}
	if _, err := ImportArcade(revised, opts); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(oldBindingPath); err != nil || string(got) != legacyBinding {
		t.Fatalf("older binding changed: %v", err)
	}
	if got, err := os.ReadFile(mediaPath); err != nil || string(got) != "owner media" {
		t.Fatalf("media changed: %v", err)
	}
	if card := readArcadeCard(t, cloneFolder); len(card.Fingerprints.Items) != 3 {
		t.Fatalf("same snapshot duplicated fingerprints: %+v", card.Fingerprints)
	}
	issues, err := catalog.Validate(root)
	if err != nil || len(issues) != 0 {
		t.Fatalf("validate: %v %+v", err, issues)
	}
}

func TestArcadeImportBlocksBindingRelocationAndSchemaChanges(t *testing.T) {
	input, classes := arcadeFixture(t)
	opts := ArcadeOptions{ImportOptions: ImportOptions{DataRoot: t.TempDir(), Apply: true}, ClassificationPath: classes, Sets: []string{"sf2ua"}}
	initial, err := ImportArcade(input, opts)
	if err != nil {
		t.Fatal(err)
	}
	clone := initial.Bindings["sf2ua"]
	cardPath := filepath.Join(opts.DataRoot, "platforms", clone.Platform, clone.Game)
	card := readArcadeCard(t, cardPath)
	card.Game.Editions = map[string]*cm.Edition{"moved": card.Game.Editions["base"]}
	card.Fingerprints.Items[0].Edition = "moved"
	writeArcadeCard(t, cardPath, card)
	revised := reviseArcadeFixture(t, input)
	blocked, err := ImportArcade(revised, opts)
	if err == nil || blocked.Applied || len(blocked.Conflicts) != 1 || !strings.Contains(blocked.Conflicts[0], "moves require review") {
		t.Fatalf("Arcade accepted an edition move: %+v %v", blocked, err)
	}
	sourcePath := filepath.Join(opts.DataRoot, "bindings", "romsets", "mame", blocked.Snapshot)
	if _, err := os.Stat(sourcePath); !os.IsNotExist(err) {
		t.Fatalf("blocked refresh left a snapshot: %v", err)
	}
	opts.Schema = 1
	if _, err := ImportArcade(input, opts); err == nil || !strings.Contains(err.Error(), "conflicts with requested schema 1") {
		t.Fatalf("schema downgrade result: %v", err)
	}
	opts.DataRoot = t.TempDir()
	v1, err := ImportArcade(input, opts)
	if err != nil || v1.Schema != 1 || v1.Bindings["sf2ua"].Edition != "" {
		t.Fatalf("explicit v1 = %+v, %v", v1, err)
	}
	opts.Schema = 0
	v1, err = ImportArcade(revised, opts)
	if err != nil || v1.Schema != 1 || v1.Bindings["sf2ua"].Edition != "" {
		t.Fatalf("v1 refresh = %+v, %v", v1, err)
	}
	opts.Schema = 2
	if _, err := ImportArcade(input, opts); err == nil || !strings.Contains(err.Error(), "conflicts with requested schema 2") {
		t.Fatalf("schema upgrade result: %v", err)
	}
}

func reviseArcadeFixture(t *testing.T, input string) string {
	t.Helper()
	z, err := zip.OpenReader(input)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	f, err := z.Open("mame.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	changed := filepath.Join(t.TempDir(), "mame.zip")
	arcadeTestZIP(t, changed, map[string]string{"mame.xml": string(b) + "\n<!-- reviewed snapshot -->\n"})
	return changed
}

func readArcadeCard(t *testing.T, folder string) *cm.Card {
	t.Helper()
	g, err := os.ReadFile(filepath.Join(folder, "game.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.ReadFile(filepath.Join(folder, "fingerprints.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := cm.Decode(filepath.Base(folder), g, f)
	if err != nil || c.Version != 2 {
		t.Fatalf("read native card: %v", err)
	}
	return c
}

func writeArcadeCard(t *testing.T, folder string, c *cm.Card) {
	t.Helper()
	g, f, err := cm.EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"game.yaml": g, "fingerprints.yaml": f} {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNativeArcadePackedRefresh(t *testing.T) {
	input, classes := arcadeFixture(t)
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Arcade")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, catalogfs.Marker), []byte(catalogfs.MarkerContent), 0644); err != nil {
		t.Fatal(err)
	}
	opts := ArcadeOptions{ImportOptions: ImportOptions{DataRoot: root, Apply: true}, ClassificationPath: classes, Sets: []string{"sf2ua"}}
	first, err := ImportArcade(input, opts)
	if err != nil || first.Schema != 2 || !first.Applied {
		t.Fatalf("first packed import = %+v, %v", first, err)
	}
	opts.Sets = []string{"sf2ua", "kinst"}
	next, err := ImportArcade(reviseArcadeFixture(t, input), opts)
	if err != nil || !next.Applied {
		t.Fatalf("packed refresh = %+v, %v", next, err)
	}
	for set, want := range map[string]int{"sf2ua": 2, "kinst": 1} {
		folder := filepath.Join(dir, next.Bindings[set].Game)
		if _, err := os.Stat(filepath.Join(folder, "metadata.zip")); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"game.yaml", "fingerprints.yaml"} {
			if _, err := os.Stat(filepath.Join(folder, name)); !os.IsNotExist(err) {
				t.Fatalf("unexpected loose %s in %s: %v", name, folder, err)
			}
		}
		g, f, err := catalogfs.ReadCardDocuments(folder, true)
		if err != nil {
			t.Fatal(err)
		}
		c, err := cm.Decode(filepath.Base(folder), g, f)
		if err != nil || c.Version != 2 || len(c.Fingerprints.Items) != want {
			t.Fatalf("%s: wrong packed card: %v", set, err)
		}
	}
	if issues, err := catalog.Validate(root); err != nil || len(issues) != 0 {
		t.Fatalf("validate packed catalog: %v %+v", err, issues)
	}
}
