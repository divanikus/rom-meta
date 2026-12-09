package dat

import "testing"

// Reviewed alternatives used the YAML encoding of DiscSetMember before
// main was added. A new zero-valued report field must not invalidate an
// existing journal's reviewed_alternatives.declaration_sha256.
func TestMigrationLegacyPressingDigest(t *testing.T) {
	members := []DiscSetMember{{Card: "Orbit", Release: "main", Slot: 1, Alternatives: []string{"alt"}}}
	got, err := discSetDigest("Edition", members)
	if err != nil || got != "b74dee017e8f5f0fcd02cc15abc6d48f0efd3a008067667c0411f742a8341602" {
		t.Fatal(got, err)
	}
}
