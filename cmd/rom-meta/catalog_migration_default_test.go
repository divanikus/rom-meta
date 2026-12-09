package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfold"
)

func TestMigrationSharedDefaultCLI(t *testing.T) {
	const game = `title: Orbit
default_release: Orbit (Disc 1)
releases:
  Orbit (Disc 1): {}
  Orbit (Disc 2): {}
  Orbit (Disc 2) (Rev 1): {}
disc_sets:
  Original:
    boot: 2
    discs:
      - {number: 1, preferred: Orbit (Disc 1)}
      - {number: 2, preferred: Orbit (Disc 2)}
`
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console", "Orbit")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "game.yaml"), game)
	run := func(dst any, args ...string) string {
		t.Helper()
		argv := append([]string{"catalog"}, args...)
		argv = append(argv, "--data-root", root, "--platform", "Console")
		if dst != nil {
			argv = append(argv, "--json")
		}
		code, out := commandOutput(t, argv...)
		if code != 0 || dst != nil && json.Unmarshal([]byte(out), dst) != nil {
			t.Fatal(argv, code, out)
		}
		return out
	}
	var draft struct {
		Rows []struct {
			Source string `yaml:"source_sha256"`
		} `yaml:"disc_sets"`
	}
	text := run(nil, "inspect", "--preview-v2", "--review-template")
	if yaml.Unmarshal([]byte(text), &draft) != nil || len(draft.Rows) != 1 {
		t.Fatal(text)
	}
	path := filepath.Join(t.TempDir(), "review.yaml")
	body := fmt.Sprintf(`platform: Console
disc_sets:
  - game: Orbit
    source_sha256: %s
    confirmed: true
    sets:
      - name: Revised
        expected_discs: 2
        discs:
          - {number: 1, disc: Orbit (Disc 1)}
          - {number: 2, disc: Orbit (Disc 2) (Rev 1)}
`, draft.Rows[0].Source)
	write(path, body)
	var blocked catalogfold.MigrationReport
	run(&blocked, "migrate", "--review", path)
	if blocked.Revision != "" || len(blocked.Holds) != 1 || len(blocked.Defaults) != 0 {
		t.Fatal(blocked)
	}
	for _, choice := range []string{"Original", "Revised"} {
		write(path, body+"    default_release: "+choice+"\n")
		var rows []inspectedCard
		run(&rows, "inspect", "--preview-v2", "--review", path)
		if len(rows) != 1 || rows[0].DefaultRelease != "Original" || rows[0].Preview.Release != choice || rows[0].Preview.Status != "projected" {
			t.Fatal(rows)
		}
		message := fmt.Sprintf("%q -> %q", "Orbit (Disc 1)", choice)
		for _, args := range [][]string{{"inspect", "--preview-v2", "--review", path}, {"migrate", "--review", path}} {
			if out := run(nil, args...); !strings.Contains(out, message) || !strings.Contains(out, `Owning releases: ["Original" "Revised"]`) {
				t.Fatal(out)
			}
		}
		var plan catalogfold.MigrationReport
		run(&plan, "migrate", "--review", path)
		if plan.Revision == "" || len(plan.Defaults) != 1 || len(plan.Assembled) != 1 || plan.Defaults[0].Name != choice || plan.Defaults[0].DefaultDisc != "Orbit (Disc 1)" || !slices.Equal(plan.Defaults[0].DefaultOwners, []string{"Original", "Revised"}) {
			t.Fatal(plan)
		}
		if choice == "Revised" {
			if out := run(nil, "migrate", "--review", path, "--apply", "--revision", plan.Revision); !strings.Contains(out, "Migrated metadata default") {
				t.Fatal(out)
			}
			var native []inspectedCard
			run(&native, "inspect")
			if len(native) != 1 || native[0].DefaultRelease != choice || native[0].DiscSets != 2 || native[0].Discs != 3 {
				t.Fatal(native)
			}
		}
	}
}
