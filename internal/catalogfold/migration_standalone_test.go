package catalogfold

import (
	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"testing"
)

func TestMigrationStandaloneReplayRequiresExactRelease(t *testing.T) {
	const key = "Orbit (Disc 1)"
	old, err := cm.Decode("Orbit", []byte("title: Orbit\ndefault_release: "+key+"\nreleases: {"+key+": {title: Orbit}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := old.WithStandaloneDiscs([]string{key})
	if err != nil {
		t.Fatal(err)
	}
	native, err := cm.PreviewV2(r, []cm.EditionPlacement{{From: "Orbit", Game: "Orbit", Edition: "lessons"}})
	if err != nil {
		t.Fatal(err)
	}
	rel := native.Game.Editions["lessons"].Releases[key]
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("unreviewed standalone")
	}
	rel.Extra = cm.Extras{"standalone_review": {Kind: yaml.ScalarNode, Tag: "!!str", Value: "reviewed-standalone-disc-v1"}}
	if err := verifyDiscAssembly(old, native); err != nil {
		t.Fatal(err)
	}
	rel.Title = "Other"
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("changed standalone metadata")
	}
	rel.Title = "Orbit"
	rel.LegacyKeys = nil
	if err := verifyDiscAssembly(old, native); err == nil {
		t.Fatal("missing legacy owner")
	}
}
