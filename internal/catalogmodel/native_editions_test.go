package catalogmodel

import (
	"bytes"
	"strings"
	"testing"
)

const editionPlacementGame = `schema_version: 2
title: Orbit Series
default_edition: base
editions:
  base:
    default_release: Orbit Plus (USA)
    releases:
      Orbit (USA): {}
      Orbit Plus (USA):
        legacy_keys: [Orbit Plus old]
        owner_note: !reviewed keep
        sources:
          museum:
            matches:
              - targets:
                  - {edition: base, release: Orbit Plus (USA)}
                target_evidence: {note: nested}
variants:
  fan: {kind: translation, based_on: {edition: base, release: Orbit Plus (USA)}}
sources:
  museum:
    matches:
      - title: Orbit Series
      - targets:
          - {edition: base, release: Orbit Plus (USA)}
          - {edition: base, release: Orbit (USA)}
        title: shared
`

const editionPlacementFingerprints = `schema_version: 2
items:
  - edition: base
    release: Orbit Plus (USA)
    file: {sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
`

func TestPlaceNativeEditions(t *testing.T) {
	original := []byte(editionPlacementGame)
	fingerprints := []byte(editionPlacementFingerprints)
	c, err := Decode("Orbit", original, fingerprints)
	if err != nil {
		t.Fatal(err)
	}
	out, err := PlaceNativeEditions(c, []EditionPlacement{{
		From: "Orbit", Game: "Orbit", Edition: "plus", Title: "Orbit Plus", BaseTitle: "Orbit",
		Releases: []string{"Orbit Plus (USA)"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Game.Title != "Orbit Series" || out.Game.Editions["base"].Title != "Orbit" || out.Game.Editions["plus"].Title != "Orbit Plus" {
		t.Fatalf("unexpected titles: %+v", out.Game)
	}
	target := Target{Edition: "plus", Release: "Orbit Plus (USA)"}
	if e, r, ok := out.Default(); !ok || e != target.Edition || r != target.Release {
		t.Fatalf("changed default: %q %q %t", e, r, ok)
	}
	if resolved, ok := out.Game.ResolveTarget("Orbit Plus old"); !ok || resolved != target ||
		out.Game.MediaOwners("plus", "")["Orbit Plus old"] != target.Release {
		t.Fatalf("changed media owner: %+v", resolved)
	}
	r := out.Game.Editions["plus"].Releases[target.Release]
	m := r.Sources["museum"].Matches[0]
	if m.Targets[0] != target || m.TargetEvidence["note"].Value != "nested" || r.Extra["owner_note"].Tag != "!reviewed" {
		t.Fatalf("changed release evidence: %+v", r)
	}
	matches := out.Game.Sources["museum"].Matches
	if len(matches[0].Targets) != 0 || matches[1].Targets[0] != target || matches[1].Targets[1].Edition != "base" {
		t.Fatalf("changed game sources: %+v", matches)
	}
	if out.Game.Variants["fan"].BasedOn.Edition != "plus" || out.Fingerprints.Items[0].Edition != "plus" ||
		out.Fingerprints.Items[0].Extra["file"].Content[1].Value != c.Fingerprints.Items[0].Extra["file"].Content[1].Value {
		t.Fatal("variant ancestry or fingerprint failed to follow its release")
	}
	raw, fp := out.OriginalDocuments()
	if bytes.Equal(raw, original) || bytes.Equal(fp, fingerprints) {
		t.Fatal("the staged card still has the original files")
	}
	r.Extra["owner_note"] = r.Extra["unused"]
	out.Game.Sources["museum"].Matches[1].Targets[0].Edition = "mutation"
	if c.Game.Sources["museum"].Matches[1].Targets[0].Edition != "base" ||
		c.Game.Editions["base"].Releases[target.Release].Extra["owner_note"].Value != "keep" ||
		c.Game.Variants["fan"].BasedOn.Edition != "base" || c.Fingerprints.Items[0].Edition != "base" {
		t.Fatal("the original model was mutated")
	}
}

func TestPlaceNativeEditionsRejectsUnsafePlacements(t *testing.T) {
	for _, tc := range []struct {
		name, edition string
		releases      []string
		addition      string
	}{
		{name: "unknown release", edition: "plus", releases: []string{"Orbit Plus old"}},
		{name: "repeated release", edition: "plus", releases: []string{"Orbit Plus (USA)", "Orbit Plus (USA)"}},
		{name: "no base", edition: "plus", releases: []string{"Orbit Plus (USA)", "Orbit (USA)"}},
		{name: "implicit whole card", edition: "plus"},
		{name: "media key", edition: "orbit plus OLD", releases: []string{"Orbit Plus (USA)"}},
		{
			name: "ambiguous release name", edition: "plus", releases: []string{"Orbit Plus (USA)"},
			addition: "\ndiscs: {Orbit Plus (USA): {}}\n",
		},
		{
			name: "edition ancestry", edition: "plus", releases: []string{"Orbit Plus (USA)"},
			addition: "\n  bridge: {kind: hack, based_on: {edition: base}}",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := editionPlacementGame + tc.addition
			if tc.name == "edition ancestry" {
				raw = strings.Replace(editionPlacementGame, "\nsources:\n", tc.addition+"\nsources:\n", 1)
			}
			c, err := Decode("Orbit", []byte(raw), nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PlaceNativeEditions(c, []EditionPlacement{{
				From: "Orbit", Game: "Orbit", Edition: tc.edition, Title: "Orbit Plus", Releases: tc.releases,
			}}); err == nil {
				t.Fatal("unsafe placement accepted")
			}
		})
	}
}
