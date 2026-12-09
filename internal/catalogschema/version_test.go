package catalogschema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaNegotiation(t *testing.T) {
	for _, data := range []string{"", "# missing optional register\n", "title: A\ncustom: {schema_version: 93}", "{}"} {
		if v, err := ExplicitVersion([]byte(data)); err != nil || v != 0 {
			t.Fatal(v, err)
		}
		if v, err := Version([]byte(data)); err != nil || v != 1 {
			t.Fatal(v, err)
		}
		if err := RequireV1([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	for v, data := range map[int]string{1: "schema_version: 1\n", 2: "{title: Test, schema_version: 2}"} {
		if got, err := Version([]byte(data)); err != nil || got != v {
			t.Fatal(got, err)
		}
		if err := RequireV1([]byte(data)); (err == nil) != (v == 1) {
			t.Fatal(err)
		}
	}
	for _, data := range []string{"schema_version: 22", "schema_version: '1'", "schema_version: null", "schema_version: 01", "schema_version: 1.0", "schema_version: [1]", "schema_version: 1\nschema_version: 2", "schema_version: 1\n---\nschema_version: 2", "version: &v 1\nschema_version: *v", "<<: {schema_version: 2}", "title: ["} {
		if _, err := Version([]byte(data)); err == nil || !strings.Contains(err.Error(), "schema_version") {
			t.Errorf("ambiguous version accepted in %q: %v", data, err)
		}
	}
	for _, key := range []string{"editions", "entries", "default_edition", "discs"} {
		if err := RequireV1([]byte("title: Lost header\n" + key + ": {}")); err == nil {
			t.Fatal(key)
		}
	}
}

func TestV1FingerprintOwnership(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "game.yaml"), []byte("title: One\nreleases: {eu: {}}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, items := range []string{"items", "roms"} {
		for _, row := range []string{"edition: original, release: eu", "disc: opening", "entry: old"} {
			data := []byte(items + ": [{release: eu}, {" + row + "}]\n")
			if err := os.WriteFile(filepath.Join(dir, "fingerprints.yaml"), data, 0644); err != nil {
				t.Fatal(err)
			}
			if err := CheckCard(dir); err == nil || !strings.Contains(err.Error(), "fingerprints.yaml") || !strings.Contains(err.Error(), "schema_version") {
				t.Errorf("guard allowed %q or did not identify document: %v", data, err)
			}
		}
	}
	for _, data := range []string{
		"example: &row {edition: original, release: eu}\nitems: [*row]",
		"example: &rows [{disc: one}]\nitems: *rows",
		"items: [{<<: {edition: original}, release: eu}]",
	} {
		if err := RequireV1([]byte(data)); err == nil {
			t.Errorf("implicit ownership allowed in %q", data)
		}
	}
	if err := RequireV1([]byte("items: [{release: eu, source: {edition: custom, disc: text, entry: old}}, {variant: fan}]")); err != nil {
		t.Fatal(err)
	}
}
