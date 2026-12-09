package dat

import (
	"fmt"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestMigrationStandaloneDraftEvidence(t *testing.T) {
	const platform = "Philips - CD-i"
	volume := func(label string, n, hash int, before bool, extra, ext string) *cm.Card {
		t.Helper()
		title, folder := "Orbit", "Orbit ("+label+")"
		key := fmt.Sprintf("Orbit (Europe) (Disc %02d) (%s)", n, label)
		if before {
			title = "Orbit - " + label
			folder = title
			key = fmt.Sprintf("%s (Europe) (Disc %d)", title, n)
		}
		game := fmt.Sprintf("title: %[1]q\ndefault_release: %[2]q\nreleases:\n  %[2]q: {title: %[1]q, regions: [Europe], authority: {source: redump, entry_name: %[2]q}%[3]s}\n", title, key, extra)
		fp := fmt.Sprintf("items: [{release: %q, file: {name: track.%s, sha1: '%040x'}}]\n", key, ext, hash)
		c, err := cm.Decode(folder, []byte(game), []byte(fp))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first := volume("One", 1, 1, false, "", "bin")
	second := volume("Two", 2, 2, false, ", tags: [revision]", "bin")
	cards := []*cm.Card{first, second}
	if len(standaloneDrafts("Console", cards)) != 0 || len(standaloneDrafts(platform, cards[:1])) != 0 {
		t.Fatal("unexpected series")
	}
	for _, other := range []*cm.Card{
		volume("Three", 3, 2, false, "", "bin"), volume("Two", 1, 2, false, "", "bin"),
		volume("one", 2, 2, false, "", "bin"), volume("Two", 2, 1, false, "", "bin"),
		volume("Two", 2, 2, false, "", "cue"), volume("Two", 2, 2, false, ", tags: [beta]", "bin"),
		volume("Two", 2, 2, false, ", hold: owner", "bin"), volume("Two", 2, 2, false, ", revision: A", "bin"),
		volume("Two", 2, 2, false, ", standalone_review: custom", "bin"),
	} {
		if len(standaloneDrafts(platform, []*cm.Card{first, other})) != 0 {
			t.Fatalf("unsafe series: %+v", other)
		}
	}
	for _, assemble := range []bool{false, true} {
		data, err := MigrationReviewTemplate(platform, cards, assemble)
		var input migrationInput
		if err != nil || cm.DecodeReview(data, &input) != nil || len(input.DiscSets) != 2 {
			t.Fatal(string(data), err)
		}
		for i, r := range input.DiscSets {
			if bool(r.Confirmed) || len(r.Standalone) != 1 || len(r.Sets) != 0 || r.Source != reviewSource(cards[i]) || !cards[i].LegacyDiscFragment(r.Standalone[0]) {
				t.Fatal(r)
			}
		}
	}
	docs := volume("La Documentation", 2, 2, false, "", "bin")
	pair := standaloneDrafts(platform, []*cm.Card{first, docs})
	if len(pair) != 2 {
		t.Fatal(pair)
	}
	for _, row := range pair {
		if !strings.Contains(row.Reason, "documentation roles") {
			t.Fatal(row)
		}
	}
	var prefix []*cm.Card
	for i, label := range []string{"One", "Two", "Three"} {
		prefix = append(prefix, volume(label, i+1, i+1, true, "", "bin"))
	}
	if len(standaloneDrafts(platform, prefix[:2])) != 0 || len(standaloneDrafts(platform, prefix)) != 3 {
		t.Fatal("title stem requires three distinct volumes")
	}
}

func TestMigrationStandaloneMixedReview(t *testing.T) {
	const key = "Guide (Disc A)"
	const one = "Orbit (Disc 1)"
	const two = "Orbit (Disc 2)"
	c, err := cm.Decode("Orbit", []byte("title: Orbit\ndefault_release: "+one+"\nreleases: {"+key+": {}, "+one+": {}, "+two+": {}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	set := reviewSet{Name: "Orbit", Expected: 2, Discs: []reviewSlot{{Number: 1, Disc: one}, {Number: 2, Disc: two}}}
	for _, r := range []discReview{{Standalone: []string{key}}, {Standalone: []string{one}, Sets: []reviewSet{set}}, {Standalone: []string{key, key}, Sets: []reviewSet{set}}} {
		if _, _, err := resolveDiscReview(c, r); err == nil {
			t.Fatal(r)
		}
	}
	next, decisions, err := resolveDiscReview(c, discReview{Standalone: []string{key}, Sets: []reviewSet{set}})
	if err != nil || len(decisions) != 2 {
		t.Fatal(decisions, err)
	}
	native, err := cm.PreviewV2(next, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, name, ok := native.Default(); !ok || name != "Orbit" {
		t.Fatal(name)
	}
	if _, ds, err := ReplayReviewedDiscs(c, native); err != nil || len(ds) != 2 {
		t.Fatal(ds, err)
	}
}

func TestMigrationStandaloneConflictingEvidence(t *testing.T) {
	for _, entry := range []string{"{tags: [Disc 1 of 2]}", "{authority: {entry_name: Orbit (Disc 2)}}", "{authority: {entry_name: Orbit (Disc 1 of 2)}}", "{tags: [Track 1]}", "{tags: [Disc 1 (Disc 2)]}"} {
		const key = "Orbit (Disc 1)"
		c, err := cm.Decode("Orbit", []byte("title: Orbit\nreleases: {"+key+": "+entry+"}\n"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := resolveDiscReview(c, discReview{Standalone: []string{key}}); err == nil {
			t.Fatal(entry)
		}
	}
}
