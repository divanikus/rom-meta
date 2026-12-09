package catalogschema

import "testing"

func TestAddonWireVersion(t *testing.T) {
	const linked = "title: Voices\naddon_for: {card: Orbit}\neditions: {base: {releases: {first: {}}}}\n"
	for _, data := range []string{"schema_version: 3\n" + linked, linked + "schema_version: 3\n"} {
		if version, err := Version([]byte(data)); err != nil || version != 2 {
			t.Fatal(version, err)
		}
		if err := RequireV1([]byte(data)); err == nil {
			t.Fatal("v1 writer accepted add-on")
		}
		if _, err := HeaderVersion([]byte(data)); err == nil {
			t.Fatal("platform header accepted add-on")
		}
	}
	for _, data := range []string{
		linked, "schema_version: 1\n" + linked, "schema_version: 2\n" + linked,
		"schema_version: '3'\n" + linked, "schema_version: 3\nitems: []",
		"schema_version: 3\ntitle: Orbit\neditions: {}",
		"schema_version: 3\naddon_for: {card: Other}\n" + linked,
		"schema_version: 3\naddon_for: {card: Other}\nitems: []",
	} {
		if _, err := Version([]byte(data)); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
}
