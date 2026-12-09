package discreview

import (
	"slices"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

const evidenceGame = `schema_version: 2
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
const evidenceFP = `schema_version: 2
items:
  - disc: Orbit (Disc 1) (Install)
    file: {name: One.bin, size: 31, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
  - disc: Orbit (Disc 2) (Play)
    file: {name: Two.bin, size: 32, sha1: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb}
`

func evidenceCard(t *testing.T, folder, body, fp string) *cm.Card {
	t.Helper()
	var b []byte
	if fp != "" {
		b = []byte(fp)
	}
	c, err := cm.Decode(folder, []byte(body), b)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func evidencePair(c *cm.Card, peers ...*cm.Card) []Finding {
	keys := []string{"Orbit (Disc 1) (Install)", "Orbit (Disc 2) (Play)"}
	return NewEvidenceIndex(append(peers, c)).Check(c, keys, []Group{{Members: []Member{{Key: keys[0], Position: 1}, {Key: keys[1], Position: 2}}}})
}

func requireEvidence(t *testing.T, got []Finding, severity string, codes ...string) {
	t.Helper()
	for _, code := range codes {
		if !slices.ContainsFunc(got, func(f Finding) bool { return f.Code == code && f.Severity == severity }) {
			t.Fatalf("missing %s %s in %+v", severity, code, got)
		}
	}
}

func TestEvidencePreservesDependencies(t *testing.T) {
	c := evidenceCard(t, "Orbit", evidenceGame, evidenceFP)
	got := evidencePair(c)
	requireEvidence(t, got, "info", "deferred_default", "risky_default", "serial_difference", "source_reference", "variant_base")
	for _, f := range got {
		if f.Severity != "info" || f.Group != 1 {
			t.Fatal(f)
		}
	}
	if !slices.Equal(got, evidencePair(c)) || DeferredDefault(c) != "Orbit (Disc 1) (Install)" || c.Game.Discs[DeferredDefault(c)].Hold == "" {
		t.Fatal("unstable findings or changed source")
	}
}

func TestEvidencePhysicalClaims(t *testing.T) {
	const peer = `schema_version: 2
title: Other
editions: {base: {releases: {copy: {}}}}
`
	const otherFP = `schema_version: 2
items:
  - edition: base
    release: copy
    file: {name: Different.iso, size: 31, sha1: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA}
`
	c := evidenceCard(t, "Orbit", evidenceGame, evidenceFP)
	x := evidenceCard(t, "Other", peer, otherFP)
	requireEvidence(t, evidencePair(c, x), "hold", "shared_payload", "incomparable_payloads")
	y := evidenceCard(t, "Other", peer, strings.Replace(otherFP, "size: 31", "size: 45", 1))
	requireEvidence(t, evidencePair(c, y), "hold", "fingerprint_size_conflict")
	const extra = `  - disc: Orbit (Disc 1) (Install)
    file: {name: Track.bin, size: 33, sha1: cccccccccccccccccccccccccccccccccccccccc}
`
	got := evidencePair(evidenceCard(t, "Orbit", evidenceGame, evidenceFP+extra), x)
	requireEvidence(t, got, "info", "shared_track")
	if slices.ContainsFunc(got, func(f Finding) bool { return f.Severity == "hold" }) {
		t.Fatal(got)
	}
	for _, test := range []struct{ name, from, to, want string }{
		{"cue", "One.bin", "One.CUE", "missing_payload"},
		{"filename", ", sha1: " + strings.Repeat("a", 40), "", "missing_payload"},
		{"zero", "size: 31", "size: 0", "missing_payload"},
		{"empty digest", strings.Repeat("a", 40), "'" + strings.Repeat("0", 40) + "'", "missing_payload"},
		{"different algorithms", "sha1: " + strings.Repeat("a", 40), "sha256: " + strings.Repeat("a", 64), "incomparable_payloads"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := evidenceCard(t, "Orbit", evidenceGame, strings.Replace(evidenceFP, test.from, test.to, 1))
			requireEvidence(t, evidencePair(c), "hold", test.want)
		})
	}
}

func TestEvidenceMetadataAndSiblingCounts(t *testing.T) {
	for _, test := range []struct{ from, to, want string }{
		{"source: redump", "source: other", "authority_mismatch"},
		{"regions: [USA]", "regions: [Europe]", "group_metadata_mismatch"},
		{"regions: [USA]", "status: beta", "non_retail"},
		{"regions: [USA]", "languages: [En]", "missing_region"},
		{"regions: [USA]", "languages: [{x: y}]", "malformed_metadata"},
		{"serial: G2", "serial: G2, version: RevA", "group_metadata_mismatch"},
		{"default_release: Orbit", "default_release: Gone", "stale_default"},
	} {
		c := evidenceCard(t, "Orbit", strings.Replace(evidenceGame, test.from, test.to, 1), evidenceFP)
		requireEvidence(t, evidencePair(c), "hold", test.want)
	}
	const extra = `editions:
  old:
    releases:
      original:
        disc_set:
          discs: [{number: 1, disc: first}, {number: 2, disc: next}, {number: 3, disc: last}]
discs:
  first: {}
  next: {}
  last: {}`
	c := evidenceCard(t, "Orbit", strings.Replace(evidenceGame, "editions: {}\ndiscs:", extra, 1), evidenceFP)
	got := evidencePair(c)
	requireEvidence(t, got, "info", "existing_set")
	requireEvidence(t, got, "hold", "disc_count_mismatch")
}

func TestEvidenceSharedDefaultAndCompanionAliases(t *testing.T) {
	const game = `schema_version: 2
title: Catalog
legacy_keys: [Old]
editions: {}
discs: {shared: {legacy_keys: [alt]}, preferred: {}}
migration_review: {source: deferred-discs-v1, default_release: shared}
`
	const linked = `schema_version: 2
title: Other
editions:
  base:
    releases:
      first:
        disc_set:
          discs: [{number: 1, disc: local}, {number: 2, card: Old, disc: preferred, alternatives: [alt]}]
      second:
        disc_set:
          discs: [{number: 1, disc: local}, {number: 2, card: Catalog, disc: shared}]
discs: {local: {}}
`
	c := evidenceCard(t, "Catalog", game, "")
	cards := []*cm.Card{c, evidenceCard(t, "Other", linked, "")}
	if err := cm.Validate(cards); err != nil {
		t.Fatal(err)
	}
	idx := NewEvidenceIndex(cards)
	ambiguous := idx.Check(c, nil, nil)
	requireEvidence(t, ambiguous, "hold", "ambiguous_default")
	if len(ambiguous) != 3 || ambiguous[1].Code != "default_owner" || ambiguous[1].Detail != "Other / base / first / 2" || ambiguous[2].Detail != "Other / base / second / 2" {
		t.Fatal(ambiguous)
	}
	found := idx.Check(c, []string{"shared", "gone"}, []Group{{Members: []Member{{Key: "shared", Position: 1}, {Key: "shared", Position: 3}}}})
	requireEvidence(t, found, "hold", "occupied_disc", "not_deferred", "missing_disc", "invalid_group", "repeated_member")
}
