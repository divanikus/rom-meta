package dat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestPreviewDeferredDraftsBindsBothGenerations(t *testing.T) {
	c := companionFixture(t, companionOne, companionTwo, nil)
	originals := []*cm.Card{c}
	data, err := MigrationReviewTemplate(testSubtitlePS, originals, true)
	if err != nil {
		t.Fatal(err)
	}
	held, err := c.WithDeferredDiscs()
	if err != nil {
		t.Fatal(err)
	}
	native, err := cm.PreviewV2(held, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "pending.yaml")
	preview := func(input string, card *cm.Card, paths ...string) (map[string]*DraftProjection, error) {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		return PreviewDeferredDrafts(testSubtitlePS, paths, originals, []*cm.Card{card})
	}
	result, err := preview(string(data), native, path)
	if err != nil {
		t.Fatal(err)
	}
	plan := result[c.Folder]
	if plan == nil || len(plan.Actions) != 1 || len(plan.Actions[0].Members) != 2 || !strings.HasPrefix(plan.Actions[0].Status, "proposed_") || plan.Sources[c.Folder] != reviewSource(native) {
		t.Fatal(plan)
	}
	if !native.HasDeferredDiscs() || !c.LegacyDiscFragment(companionOne) {
		t.Fatal("mutated inputs")
	}
	pending, err := LoadMigrationReview(path, testSubtitlePS, originals)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := pending.ResolveDiscs(c, true); err == nil {
		t.Fatal("preview granted approval")
	}
	for _, edit := range [][2]string{{"confirmed: false", "confirmed: true"}, {reviewSource(c), strings.Repeat("a", 64)}, {"expected_discs: 2", "expected_discs: 3"}, {"number: 1", "number: 7"}, {"number: 2", "extra_key: 2"}, {testSubtitlePS, "Other"}} {
		input := strings.Replace(string(data), edit[0], edit[1], 1)
		if input == string(data) {
			t.Fatal(edit)
		}
		if _, err := preview(input, native, path); err == nil {
			t.Fatal(edit)
		}
	}
	g, f := native.OriginalDocuments()
	changed, err := cm.Decode(native.Folder, append(g, []byte("# owner edit\n")...), f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := preview(string(data), changed, path); err == nil {
		t.Fatal("accepted drift")
	}
	if _, err := preview(string(data), native, path, path); err == nil {
		t.Fatal("accepted duplicate")
	}
}

func TestDeferredVolumeHints(t *testing.T) {
	var cards []*cm.Card
	for i, label := range []string{"One", "Two"} {
		key := "Orbit (Europe) (Disc " + string(rune('1'+i)) + ") (" + label + ")"
		fp := "items: [{release: '" + key + "', file: {name: track.bin, sha1: '" + strings.Repeat(string(rune('a'+i)), 40) + "'}}]\n"
		c, err := cm.Decode("Orbit ("+label+")", []byte("title: Orbit\ndefault_release: "+key+"\nreleases:\n  "+key+": {title: Orbit, regions: [Europe], authority: {source: redump, entry_name: "+key+"}}\n"), []byte(fp))
		if err != nil {
			t.Fatal(err)
		}
		held, err := c.WithDeferredDiscs()
		if err != nil {
			t.Fatal(err)
		}
		v, err := cm.PreviewV2(held, nil)
		if err != nil {
			t.Fatal(err)
		}
		cards = append(cards, v)
	}
	if len(DeferredVolumes("Philips - CD-i", cards)) != 2 || len(DeferredVolumes("Other", cards)) != 0 || len(DeferredVolumes("Philips - CD-i", cards[:1])) != 0 {
		t.Fatal("unexpected volume hints")
	}
}
