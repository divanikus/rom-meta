package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"rommeta/internal/discreview"
	"strings"
	"testing"
)

func TestCatalogDiscReview(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console", "Story")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	game := `schema_version: 2
title: Story
editions: {}
discs:
  Story (Bonus Disc): {hold: disc fragment without an accepted set}
migration_review:
  source: deferred-discs-v1
  reasons: ['entry "Story (Bonus Disc)": disc fragment without an accepted set']
`
	if err := os.WriteFile(filepath.Join(dir, "game.yaml"), []byte(game), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"catalog", "disc-review", "--data-root", root, "--platform", "Console"}
	code, out := commandOutput(t, append(args, "--json")...)
	var report discreview.Report
	if code != 0 || json.Unmarshal([]byte(out), &report) != nil || len(report.Cards) != 1 || report.Fragments != 1 || report.Cards[0].Fragments[0].Role != "bonus" || report.Counts["blocked"] != 1 || len(report.Cards[0].Hypotheses) != 1 || report.Cards[0].Hypotheses[0].Kind != "bonus_owner" {
		t.Fatal(code, out)
	}
	if code, out := commandOutput(t, args...); code != 0 || !strings.Contains(out, "ungrouped") || !strings.Contains(out, "missing_payload") || !strings.Contains(out, "hint bonus_owner") {
		t.Fatal(out)
	}
	if code, out := commandOutput(t, append(args, "--draft-sets")...); code != 0 || !strings.Contains(out, "disc_sets: []") {
		t.Fatal(code, out)
	}
	for _, tail := range [][]string{{"--draft-sets", "--json"}, {"--draft-sets", "--platform", "Second"}, {"--apply"}, {"--original-root", root}, {"--platform", "Console"}, {"--review", "missing.yaml"}, {"argument"}} {
		if code, _ := commandOutput(t, append(args, tail...)...); code == 0 {
			t.Fatal(tail)
		}
	}
	if code, _ := commandOutput(t, "catalog", "disc-review"); code == 0 {
		t.Fatal("implicit platform")
	}
}
