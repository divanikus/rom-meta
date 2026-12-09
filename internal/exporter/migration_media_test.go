package exporter

import (
	"path/filepath"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestMigrationMediaOverrides(t *testing.T) {
	card, err := cm.Decode("Orbit", []byte(`schema_version: 2
title: Orbit
editions:
  base:
    releases: {local: {}, repeated: {}}
  plus:
    releases: {new: {legacy_keys: [old]}, repeated: {}}
discs: {first: {hold: review}}
variants: {fan: {kind: hack}}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	pin := MediaOverride{Game: "platforms/Console/Orbit", Release: "old", Role: "cover", Path: "media/local/front.png"}
	p := Profile{Selection: Selection{Media: map[string]Rule{"cover": {}}}, MediaOverrides: []MediaOverride{pin, {Game: "platforms/Other/Orbit"}}}
	project := func() ([]MediaOverride, error) { return QualifyMediaOverrides("Console", []*cm.Card{card}, p) }
	got, err := project()
	if err != nil || len(got) != 1 || got[0].Edition != "plus" || got[0].Release != "new" || got[0].Path != pin.Path || p.MediaOverrides[0] != pin {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"repeated", "first", "fan", "missing"} {
		p.MediaOverrides[0].Release = bad
		if _, err := project(); err == nil {
			t.Fatal(bad)
		}
	}
	p.MediaOverrides[0] = pin
	p.MediaOverrides = append(p.MediaOverrides, got[0])
	if _, err := project(); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal(err)
	}
	root := t.TempDir()
	g := &game{native: true, edition: "plus", path: filepath.Join(root, pin.Game)}
	if _, err := pinnedMedia(root, g, "old", "x", p, true, "cover", "sys"); err == nil || !strings.Contains(err.Error(), "explicit edition") {
		t.Fatal(err)
	}
}
