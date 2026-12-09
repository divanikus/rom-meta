package catalog

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfstest"
)

func arcadeValidationFixture(t *testing.T, game, fp, scope string) string {
	t.Helper()
	root := t.TempDir()
	platform := filepath.Join(root, "platforms", "Arcade")
	dir := filepath.Join(root, "bindings", "romsets", "mame", "sample")
	if !strings.HasPrefix(game, "schema_version: 2") {
		writeFile(t, filepath.Join(platform, "_catalog.yaml"), "schema_version: 0\n")
		writeFile(t, filepath.Join(platform, "_platform.yaml"), "name: Arcade\n")
	}
	writeFile(t, filepath.Join(platform, "Orbit", "game.yaml"), "title: Orbit\narcade: {platform: Arcade - Test, kind: hardware, naming_evidence: example}\n"+game)
	writeFile(t, filepath.Join(platform, "Orbit", "fingerprints.yaml"), "items:\n  - "+fp+"release: retail\n    source: {snapshot: sample, entry_name: orbit}\n    file: {kind: rom-component, name: chip.bin, size: 2, sha1: '1111111111111111111111111111111111111111'}\n")
	var source strings.Builder
	source.WriteString("snapshot: sample\n")
	for _, prefix := range []string{"", "classifications: ", "routing: "} {
		name := strings.TrimSuffix(prefix, ": ") + "input.dat"
		writeFile(t, filepath.Join(dir, name), name)
		if prefix == "" {
			fmt.Fprintf(&source, "file: %s\nsha256: '%x'\n", name, sha256.Sum256([]byte(name)))
		} else {
			fmt.Fprintf(&source, "%s{file: %s, sha256: '%x'}\n", prefix, name, sha256.Sum256([]byte(name)))
		}
	}
	writeFile(t, filepath.Join(dir, "_source.yaml"), source.String())
	writeFile(t, filepath.Join(dir, "catalog.yaml"), "sets:\n  orbit: {platform: Arcade, game: Orbit, family: Arcade - Test, hardware: Arcade - Test, release: retail"+scope+"}\n")
	return root
}

const arcadePayload = "{authority: {source: mame, entry_name: orbit}, mame: {snapshot: sample, hardware: Arcade - Test}}"

func TestValidateMigratedMAME(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := arcadeValidationFixture(t, "releases: {retail: "+arcadePayload+"}\n", "", "")
		if packed {
			catalogfstest.Pack(t, filepath.Join(root, "platforms", "Arcade"))
		}
		path := filepath.Join(root, "bindings", "romsets", "mame", "sample", "catalog.yaml")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if issues, err := Validate(root); err != nil || len(issues) > 0 {
			t.Fatalf("v1: %v %v", issues, err)
		}
		plan, err := catalogfold.Migrate(t.Context(), root, "Arcade", catalogfold.MigrationOptions{})
		if err != nil || plan.Revision == "" {
			t.Fatal(plan, err)
		}
		done, err := catalogfold.Migrate(t.Context(), root, "Arcade", catalogfold.MigrationOptions{Apply: true, Revision: plan.Revision})
		if err != nil || !done.Published {
			t.Fatal(done, err)
		}
		if now, e := os.ReadFile(path); e != nil || string(b) != string(now) {
			t.Fatal("snapshot binding changed", e)
		}
		if issues, err := Validate(root); err != nil || len(issues) > 0 {
			t.Fatalf("v2: %v %v", issues, err)
		}
	}
}

func TestValidateMAMEEdition(t *testing.T) {
	const base = "schema_version: 2\ndefault_edition: base\neditions:\n  base: {releases: {retail: " + arcadePayload + "}}\n"
	const both = base + "  plus: {releases: {retail: " + arcadePayload + "}}\n"
	for _, tc := range []struct{ name, game, fp, scope, want string }{
		{"legacy unique", base, "base", "", ""},
		{"unique nondefault", strings.Replace(both, "retail", "other", 1), "plus", "", ""},
		{"ambiguous", both, "base", "", "ambiguous release retail"},
		{"explicit", both, "plus", ", edition: plus", ""},
		{"unknown", both, "base", ", edition: absent", "unknown release retail"},
		{"wrong fingerprint", both, "base", ", edition: plus", "fingerprint disagrees"},
		{"malformed", both, "base", ", edition: []", "invalid edition"},
		{"v1 edition", "releases: {retail: " + arcadePayload + "}\n", "", ", edition: plus", "edition on a v1 card"},
		{"wrong hardware", strings.Replace(base, "hardware: Arcade - Test", "hardware: Arcade - Other", 1), "base", "", "release hardware disagrees"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fp := ""
			if tc.fp != "" {
				fp = "edition: " + tc.fp + "\n    "
			}
			root := arcadeValidationFixture(t, tc.game, fp, tc.scope)
			issues, err := Validate(root)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" && len(issues) == 0 {
				return
			}
			for _, issue := range issues {
				if tc.want != "" && strings.Contains(issue.Message, tc.want) {
					return
				}
			}
			t.Fatalf("want %q, got %v", tc.want, issues)
		})
	}
}

// The first binding for a card need not own its first component.
func TestValidateMAMEComponentsBySet(t *testing.T) {
	clone := strings.Replace(arcadePayload, "entry_name: orbit", "entry_name: orbit2", 1)
	game := "schema_version: 2\neditions:\n  base: {releases: {retail: " + arcadePayload + ", clone: " + clone + "}}\n"
	root := arcadeValidationFixture(t, game, "edition: base\n    ", "")
	path := filepath.Join(root, "bindings", "romsets", "mame", "sample", "catalog.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(b)+"  orbit2: {platform: Arcade, game: Orbit, family: Arcade - Test, hardware: Arcade - Test, release: clone}\n")
	fp := filepath.Join(root, "platforms", "Arcade", "Orbit", "fingerprints.yaml")
	const content = "items: [{edition: base, release: clone, source: {snapshot: sample, entry_name: orbit2}, file: {kind: rom-component, name: other.bin}}]\n"
	writeFile(t, fp, content)
	if issues, err := Validate(root); err != nil || len(issues) > 0 {
		t.Fatal(issues, err)
	}
	writeFile(t, fp, strings.Replace(content, "release: clone", "release: retail", 1))
	if issues, err := Validate(root); err != nil || len(issues) != 1 || !strings.Contains(issues[0].Message, "fingerprint disagrees with snapshot binding: orbit2") {
		t.Fatal(issues, err)
	}
}
