package dat

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogmodel"
)

func TestV2HeaderlessCopyRejectsLegacyImport(t *testing.T) {
	legacy := []byte("title: Orbit\nreleases: {}\n")
	native := []byte("schema_version: 2\ntitle: Orbit\neditions: {}\n")
	fp := []byte("schema_version: 2\nitems: []\n")
	for _, pair := range [][2][]byte{{native, nil}, {legacy, fp}} {
		if _, err := identifyExistingBundle("Orbit", pair[0], pair[1]); err == nil || !strings.Contains(err.Error(), "schema_version") {
			t.Fatal(err)
		}
	}
}

func TestV2CaseOnlyFolderCollision(t *testing.T) {
	rows := []datGame{{Name: "Quest of Earth (USA)"}, {Name: "Quest Of Earth (Europe)"}}
	first := bundleV2Games(rows)
	slices.Reverse(rows)
	if len(first) != 2 || strings.EqualFold(first[0].Folder, first[1].Folder) || !reflect.DeepEqual(first, bundleV2Games(rows)) {
		t.Fatal(first)
	}
}

func TestV2ReviewSplitAndDiscTransfer(t *testing.T) {
	p := Plan{Authority: "redump", PlatformName: "Console"}
	var rows []datGame
	for _, n := range []string{"Orbit (Europe)", "Orbit (USA)", "Orbit Plus (Disc A)", "Orbit Plus (Disc B)"} {
		rows = append(rows, datGame{Name: n, ROMs: []datROM{{Name: n + ".bin"}}})
	}
	cards, _, err := buildV2(p, bundleV2Games(rows), ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	decisions := []v2EditionInput{{From: "Orbit", Game: "Orbit", Edition: "US", Releases: []string{"Orbit (USA)"}}, {From: "Orbit Plus", Game: "Orbit", Edition: "plus"}, {From: "Orbit", Game: "Orbit", Edition: "original"}}
	cards, err = placeV2Editions(cards, decisions, p, ImportOptions{})
	if err != nil || len(cards) != 1 {
		t.Fatal(err, cards)
	}
	if err = catalogmodel.Validate(cards); err != nil {
		t.Fatal(err)
	}
	c := cards[0]
	if len(c.Game.Editions) != 3 || c.Game.DefaultEdition != "original" || len(c.Game.Discs) != 2 || len(c.Fingerprints.Items) != 4 || c.Game.Editions["US"].DefaultRelease != "Orbit (USA)" || c.Game.Editions["original"].DefaultRelease != "Orbit (Europe)" {
		t.Fatal(c.Game)
	}
	for _, fp := range c.Fingerprints.Items {
		if fp.Disc == "" && c.Game.Editions[fp.Edition].Releases[fp.Release] == nil {
			t.Fatal(fp)
		}
	}
}

func TestV2PreviewWithoutStage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "small.dat")
	if err := os.WriteFile(path, []byte(`<datafile><header><name>Console</name><author>No-Intro</author></header><game name="Test (USA)"><rom name="Test.bin"/></game></datafile>`), 0600); err != nil {
		t.Fatal(err)
	}
	opts := ImportOptions{DataRoot: filepath.Join(dir, "absent"), Schema: 2}
	r, err := Import(path, opts)
	if err != nil || r.ReleaseCount != 1 || r.WrittenFileCount != 0 {
		t.Fatal(r, err)
	}
	opts.Apply = true
	if _, err = Import(path, opts); err == nil {
		t.Fatal("unscoped apply accepted")
	}
	if _, err = os.Stat(opts.DataRoot); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestV2HeaderPreservesOwnerData(t *testing.T) {
	p := Plan{PlatformName: "Console", Authority: "redump", DatasetName: "Clean", Version: "2"}
	old := []byte("schema_version: 2\nplatform: Console\ntitle: Custom\ngenerated_from: {source: redump, version: '1', owner: hand, layout_hint: old}\n")
	data, err := nativeHeader(old, "_catalog.yaml", p)
	if err != nil || !strings.Contains(string(data), "owner: hand") || !strings.Contains(string(data), "title: Custom") || strings.Contains(string(data), "layout_hint") {
		t.Fatal(string(data), err)
	}
	p.Authority = "other"
	if _, err = nativeHeader(old, "_catalog.yaml", p); err == nil {
		t.Fatal("accepted foreign authority")
	}
}
