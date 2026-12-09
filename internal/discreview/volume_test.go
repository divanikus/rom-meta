package discreview

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

const sampleVolumeKey = "Course (Europe) (Disc 2) (Unit B)"
const sampleVolumeGame = `schema_version: 2
title: Course
owner_rating: 9
editions: {}
discs:
  Course (Europe) (Disc 2) (Unit B):
    title: Course
    hold: disc fragment without an accepted set
    regions: Europe
    aliases: [Lesson]
    legacy_keys: [Former]
    authority: {source: redump, entry_name: Course (Europe) (Disc 2) (Unit B), entry_id: '003'}
    custom: {nested: [7]}
migration_review:
  source: deferred-discs-v1
  reasons:
    - 'entry "Course (Europe) (Disc 2) (Unit B)": disc fragment without an accepted set'
    - 'default_release: "Course (Europe) (Disc 2) (Unit B)" has no playable release'
  default_release: Course (Europe) (Disc 2) (Unit B)
variants:
  fan: {kind: translation, based_on: {disc: Course (Europe) (Disc 2) (Unit B), note: keep}}
  other: {kind: patch, based_on: {variant: fan}}
sources:
  sample:
    id: '005'
    matches:
      - targets: [{disc: Course (Europe) (Disc 2) (Unit B)}]
        target_evidence: {note: keep}
      - targets: [{variant: fan}, {disc: Course (Europe) (Disc 2) (Unit B)}]
        detail: shared
`
const sampleVolumeFP = `schema_version: 2
custom: preserve
items:
  - {id: main, disc: Course (Europe) (Disc 2) (Unit B), file: {name: track.bin, size: 12, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}}
  - {id: cue, disc: Course (Europe) (Disc 2) (Unit B), file: {name: sheet.cue}}
  - {id: edited, variant: fan, file: {name: fan.bin}}
`

func TestProjectVolumePreservesNativeEvidence(t *testing.T) {
	c := evidenceCard(t, "Course (Unit B)", sampleVolumeGame, sampleVolumeFP)
	first := func(s string) string {
		return strings.NewReplacer("Disc 2", "Disc 1", "Unit B", "Unit A", strings.Repeat("a", 40), strings.Repeat("b", 40)).Replace(s)
	}
	peer := evidenceCard(t, "Course (Unit A)", first(sampleVolumeGame), first(sampleVolumeFP))
	if dat.DeferredVolumes("Philips - CD-i", []*cm.Card{c, peer})[c.Folder] != sampleVolumeKey {
		t.Fatal("missing series proposal")
	}
	c.Game.Discs[sampleVolumeKey].Title = "Edited title"
	got, err := projectVolume(c, sampleVolumeKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := cm.Validate([]*cm.Card{got, peer}); err != nil {
		t.Fatal(err)
	}
	if ed, r, ok := got.Default(); !ok || ed != "base" || r != sampleVolumeKey || got.HasDeferredDiscs() || len(got.Game.Discs) != 0 {
		t.Fatal("missing direct default")
	}
	release := got.Game.Editions["base"].Releases[sampleVolumeKey]
	if release.Title != "Edited title" || release.Authority["entry_id"].Value != "003" || !slices.Equal(release.Regions, []string{"Europe"}) || !slices.Equal(release.Aliases, []string{"Lesson"}) || !slices.Equal(release.LegacyKeys, []string{"Former", sampleVolumeKey}) || release.Extra["standalone_review"].Value != "reviewed-standalone-disc-v1" || release.Extra["custom"].Content[1].Content[0].Value != "7" || got.Game.Extra["owner_rating"].Value != "9" {
		t.Fatal("lost release or DAT refresh evidence")
	}
	target := cm.Target{Edition: "base", Release: sampleVolumeKey}
	s := got.Game.Sources["sample"]
	if s.Extra["id"].Value != "005" || s.Matches[0].TargetEvidence["note"].Value != "keep" || s.Matches[0].Targets[0] != target || s.Matches[1].Targets[0].Variant != "fan" || s.Matches[1].Targets[1] != target || s.Matches[1].Extra["detail"].Value != "shared" {
		t.Fatal("lost provider scope")
	}
	b := got.Game.Variants["fan"].BasedOn
	if b.Disc != "" || b.Edition != "base" || b.Release != sampleVolumeKey || b.Extra["note"].Value != "keep" || got.Game.Variants["other"].BasedOn.Variant != "fan" {
		t.Fatal("lost variant links")
	}
	fp := got.Fingerprints
	if fp.Extra["custom"].Value != "preserve" || len(fp.Items) != 3 || fp.Items[2].Variant != "fan" || fp.Items[0].ID != "main" || fp.Items[1].ID != "cue" {
		t.Fatal("lost fingerprints")
	}
	for _, f := range fp.Items[:2] {
		if f.Disc != "" || f.Edition != "base" || f.Release != sampleVolumeKey {
			t.Fatal(f)
		}
	}
	g, p := got.OriginalDocuments()
	if bytes.Contains(g, []byte("migration_review")) || !bytes.Contains(p, []byte("track.bin")) {
		t.Fatal("stale returned documents")
	}
	if _, err := projectVolume(got, sampleVolumeKey); err == nil {
		t.Fatal("duplicate promotion")
	}
	release.Extra["custom"].Content[1].Content[0].Value = "changed"
	s.Matches[0].Targets[0] = cm.Target{}
	if c.Game.Discs[sampleVolumeKey].Extra["custom"].Content[1].Content[0].Value != "7" || c.Game.Sources["sample"].Matches[0].Targets[0].Disc != sampleVolumeKey || c.Game.Variants["fan"].BasedOn.Disc != sampleVolumeKey || c.Fingerprints.Items[0].Disc != sampleVolumeKey || !c.DeferredFragment(sampleVolumeKey) {
		t.Fatal("mutated input")
	}
}

func TestProjectVolumeRejectsStaleOrConflictingEvidence(t *testing.T) {
	for _, test := range []struct{ from, to string }{
		{"default_release: Course", "default_release: Missing"},
		{"source: deferred-discs-v1", "source: other"},
		{"has no playable release", "matches multiple logical releases abc"},
		{"  reasons:", "  owner: independent\n  reasons:"},
		{"    custom:", "    standalone_review: existing\n    custom:"},
		{"    custom:", "    other: {kind: auxiliary}\n    custom:"},
		{"    custom:", "    sources: {}\n    custom:"},
		{"    custom:", "    revision: [ambiguous]\n    custom:"},
		{"entry_name: Course", "entry_name: Another"},
		{"editions: {}", "editions: {base: {releases: {present: {}}}}"},
		{"discs:\n", "discs:\n  another: {}\n"},
	} {
		body := strings.Replace(sampleVolumeGame, test.from, test.to, 1)
		c := evidenceCard(t, "Course", body, sampleVolumeFP)
		if _, err := projectVolume(c, sampleVolumeKey); err == nil {
			t.Fatalf("accepted %q", test.to)
		}
	}
	c := evidenceCard(t, "Course", sampleVolumeGame, "")
	if _, err := projectVolume(c, sampleVolumeKey); err == nil {
		t.Fatal("missing register")
	}
}
