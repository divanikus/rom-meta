package romm

import (
	"rommeta/internal/exporter"
	"strings"
	"testing"
)

func TestRefuseAddonSnapshot(t *testing.T) {
	doc := []byte("schema_version: 3\ntitle: Voices\naddon_for: {card: Orbit}\neditions: {base: {releases: {one: {}}}}\n")
	record := exporter.Record{Game: "platforms/Console/Voices", Edition: "base", Release: "one", MatchedBy: "hash"}
	if _, _, err := projectOwner(record, doc, nil, VerificationProof{}); err == nil || !strings.Contains(err.Error(), "add-on") {
		t.Fatal(err)
	}
}
