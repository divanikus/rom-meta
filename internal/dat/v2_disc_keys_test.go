package dat

import (
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogmodel"
)

func TestInferV2DiscKeysKeepsReferencesAndHolds(t *testing.T) {
	raw := []byte(`title: Orbit
default_release: first
releases:
  first: {authority: {entry_name: "Orbit (Disc A)"}}
  second: {authority: {entry_name: "Orbit (Disc B)"}}
  "Review (Disc 1)": {authority: {version: "1"}}
  "Review (Disc 2)": {authority: {version: "2"}}
  "Broken (Disc 1)": {}
  "Broken (Disc 2)": {}
  "Accepted (Disc 1)": {}
  "Accepted (Disc 2)": {}
  fragment: {tags: ["Disc A"]}
disc_sets:
  Existing:
    discs: [{number: 1, preferred: "Accepted (Disc 1)"}, {number: 2, preferred: "Accepted (Disc 2)"}]
  Bad:
    discs: [{number: 1, preferred: "Broken (Disc 1)"}, {number: 3, preferred: "Broken (Disc 2)"}]
`)
	c, err := catalogmodel.Decode("Example", raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	pristine, err := catalogmodel.Decode("Example", raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := InferV2DiscKeys(c)
	if got.Added != 0 || got.Candidates != 1 || got.Held != 2 || len(got.Entries) != 3 {
		t.Fatal(got)
	}
	d := got.Entries[0]
	if d.Name != "Orbit" || d.Card != "Example" || d.Status != "candidate" || len(d.Members) != 2 || d.Members[0].Release != "first" || d.Members[0].Evidence != "Orbit (Disc A)" || d.Members[1].Slot != 2 || d.Members[1].Token != "B" {
		t.Fatal(d)
	}
	if got.Entries[1].Reason != "mixed disc versions" || got.Entries[2].Members[0].Release != "fragment" {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(c, pristine) || !reflect.DeepEqual(InferV2DiscKeys(c), got) {
		t.Fatal("preview modified its input or changed on repeat")
	}
}

func TestInferV2DiscKeysRejectsOccupiedNames(t *testing.T) {
	for _, extra := range []string{
		"  Orbit: {}\n",
		"variants: {orbit: {kind: mod}}\n",
		"  a: {}\n  b: {}\ndisc_sets:\n  Orbit:\n    discs: [{number: 1, preferred: a}, {number: 2, preferred: b}]\n",
	} {
		c, err := catalogmodel.Decode("Example", []byte("title: Story\nreleases:\n  Orbit (Disk 1): {}\n  Orbit (Disk 2): {}\n"+extra), nil)
		if err != nil {
			t.Fatal(err)
		}
		got := InferV2DiscKeys(c)
		if got.Candidates != 0 || got.Held != 1 || !strings.Contains(got.Entries[0].Reason, "collides") {
			t.Fatal(extra, got)
		}
	}
}

func TestInferV2DiscKeysKeepsConflictingEvidenceForReview(t *testing.T) {
	c, err := catalogmodel.Decode("Example", []byte(`title: Orbit
releases:
  "Orbit (Disc 1)": {regions: [Japan]}
  "Orbit (Disc 2)": {regions: [Europe]}
  "Story (Disc 1)": {authority: {entry_name: "Story (Disc 2)"}}
  "Story (Disc 2)": {}
  "Zoom (Disc 1)": {}
  "Zoom (Disc 2)": {}
  "zoom (Disc 1)": {}
  "zoom (Disc 2)": {}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := InferV2DiscKeys(c)
	if got.Held != 4 || got.Candidates != 0 || !strings.Contains(got.Entries[0].Reason, "regions") || !strings.Contains(got.Entries[1].Reason, "conflicting") || !strings.Contains(got.Entries[2].Reason, "case") || !strings.Contains(got.Entries[3].Reason, "case") {
		t.Fatal(got)
	}
}

func TestV2DATSetDoesNotClaimExistingMediaName(t *testing.T) {
	cards, r, err := buildV2(Plan{Authority: "redump"}, []gameBundle{{Folder: "Orbit", Title: "Orbit", Releases: []datGame{{Name: "ORBIT"}, {Name: "Orbit (Disc 1)"}, {Name: "Orbit (Disc 2)"}}}}, ImportOptions{})
	if err != nil || r.Held != 1 || r.Added != 0 || !strings.Contains(r.Entries[0].Reason, "collides") {
		t.Fatal(r, err)
	}
	if len(cards[0].Game.Editions["base"].Releases) != 1 || cards[0].Game.Discs["Orbit (Disc 1)"].Hold == "" {
		t.Fatal(cards[0])
	}
}
