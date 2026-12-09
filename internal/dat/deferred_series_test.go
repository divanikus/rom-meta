package dat

import (
	"fmt"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func seriesMember(t *testing.T, number int, label string, reviewed bool) *cm.Card {
	t.Helper()
	key := fmt.Sprintf("Orbit (Europe) (Disc %d) (%s)", number, label)
	body := "title: Orbit\ndefault_release: " + key + "\nreleases:\n  " + key + ": {title: Orbit, regions: [Europe], authority: {source: redump, entry_name: " + key + "}}\n"
	fp := "items: [{release: '" + key + "', file: {name: track.bin, size: 12, sha1: '" + strings.Repeat(string(rune('a'+number)), 40) + "'}}]\n"
	c, err := cm.Decode("Orbit ("+label+")", []byte(body), []byte(fp))
	if err != nil {
		t.Fatal(err)
	}
	if reviewed {
		c, _, err = resolveDiscReview(c, discReview{Standalone: []string{key}})
	} else {
		c, err = c.WithDeferredDiscs()
	}
	if err != nil {
		t.Fatal(err)
	}
	v, err := cm.PreviewV2(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDeferredSeriesIndependentConfirmation(t *testing.T) {
	const platform = "Philips - CD-i"
	a, b := seriesMember(t, 1, "One", true), seriesMember(t, 2, "Two", false)
	got := DeferredVolumes(platform, []*cm.Card{b, a})
	if len(got) != 1 || got[b.Folder] != "Orbit (Europe) (Disc 2) (Two)" {
		t.Fatal(got)
	}
	if len(a.Game.Discs) != 0 || a.Fingerprints.Items[0].Disc != "" || a.Fingerprints.Items[0].Edition != "base" || !b.HasDeferredDiscs() {
		t.Fatal("mutated inputs")
	}
	if len(standaloneDrafts(platform, []*cm.Card{a, b})) != 0 {
		t.Fatal("v2 evidence entered a v1 draft")
	}
	done := seriesMember(t, 2, "Two", true)
	if len(DeferredVolumes(platform, []*cm.Card{a, done})) != 0 {
		t.Fatal("reviewed cards offered twice")
	}
	for _, edit := range []string{"marker", "name", "version", "region", "legacy", "default", "hash", "extra", "status", "deferred"} {
		t.Run(edit, func(t *testing.T) {
			v := seriesMember(t, 1, "One", true)
			e := v.Game.Editions["base"]
			r := e.Releases[e.DefaultRelease]
			switch edit {
			case "marker":
				delete(r.Extra, "standalone_review")
			case "name":
				delete(r.Authority, "entry_name")
			case "version":
				r.Authority["version"] = v2Fields(map[string]string{"version": "2"})["version"]
			case "region":
				r.Regions = []string{"Japan"}
			case "legacy":
				r.LegacyKeys = nil
			case "default":
				e.DefaultRelease = ""
			case "hash":
				v.Fingerprints.Items[0].Extra = b.Fingerprints.Items[0].Extra
			case "extra":
				e.Releases["other"] = &cm.Release{}
			case "status":
				r.Status = "beta"
			case "deferred":
				v.Game.Extra = cm.Extras{"migration_review": b.Game.Extra["migration_review"]}
			}
			if got := DeferredVolumes(platform, []*cm.Card{v, b}); len(got) != 0 {
				t.Fatal(got)
			}
		})
	}
}
