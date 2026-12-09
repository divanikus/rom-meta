package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfold"
)

func TestMigrationAddonReviewCLI(t *testing.T) {
	root := t.TempDir()
	const platform = "Console"
	const key = "Voices (Japan) (Disc 2) (Cast)"
	for _, name := range []string{"Orbit", "Voices"} {
		dir := filepath.Join(root, "platforms", platform, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		release := key
		if name == "Orbit" {
			release = "Orbit (Japan)"
		}
		game := fmt.Sprintf("title: %[1]q\ndefault_release: %[2]q\nreleases:\n  %[2]q: {title: %[1]q, regions: [Japan], authority: {source: redump, entry_name: %[2]q}}\n", name, release)
		fp := fmt.Sprintf("items:\n  - {release: %q, file: {name: %s.bin}}\n", release, name)
		for file, body := range map[string]string{"game.yaml": game, "fingerprints.yaml": fp} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := func(dst any, args ...string) string {
		t.Helper()
		argv := append([]string{"catalog"}, args...)
		argv = append(argv, "--data-root", root, "--platform", platform)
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
	if yaml.Unmarshal([]byte(text), &draft) != nil || len(draft.Rows) != 1 || strings.Contains(text, "addon_for:") {
		t.Fatal(text)
	}
	review := filepath.Join(t.TempDir(), "review.yaml")
	body := fmt.Sprintf("platform: Console\ndisc_sets:\n  - game: Voices\n    source_sha256: %s\n    confirmed: true\n    addon_for: {card: Orbit, releases: [%q]}\n", draft.Rows[0].Source, key)
	if err := os.WriteFile(review, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	var rows []inspectedCard
	run(&rows, "inspect", "--preview-v2", "--review", review)
	if len(rows) != 2 || rows[1].Folder != "Voices" || rows[1].AddonFor != "" || rows[1].Preview.AddonFor != "Orbit" || rows[1].Preview.Release != key {
		t.Fatal(rows)
	}
	if out := run(nil, "inspect", "--preview-v2", "--review", review); !strings.Contains(out, `Add-on for "Orbit" (inventory only, game schema 3)`) {
		t.Fatal(out)
	}
	var plan catalogfold.MigrationReport
	run(&plan, "migrate", "--review", review)
	if plan.Revision == "" || len(plan.Addons) != 1 || plan.Addons[0].Name != key || plan.Addons[0].AddonFor != "Orbit" || len(plan.Standalone)+len(plan.Assembled) != 0 {
		t.Fatal(plan)
	}
	if out := run(nil, "migrate", "--review", review, "--apply", "--revision", plan.Revision); !strings.Contains(out, fmt.Sprintf("Migrated add-on release %q / %q for %q (inventory only)", "Voices", key, "Orbit")) {
		t.Fatal(out)
	}
	run(&rows, "inspect")
	if rows[1].Version != 3 || rows[1].AddonFor != "Orbit" || rows[1].Releases != 1 || rows[1].DiscSets != 0 || len(rows[0].Addons) != 1 || rows[0].Addons[0] != "Voices" {
		t.Fatal(rows)
	}
}
