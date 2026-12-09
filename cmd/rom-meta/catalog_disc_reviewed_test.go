package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

func TestDiscApplyReviewedCLI(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console", "Orbit")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(dir, "game.yaml")
	fp := filepath.Join(dir, "fingerprints.yaml")
	form := filepath.Join(t.TempDir(), "reviewed.yaml")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const original = `schema_version: 2
title: Orbit
editions: {}
discs:
  Orbit (Disc 1): {hold: disc fragment without an accepted set, regions: [USA], authority: {source: redump, entry_name: Orbit (Disc 1)}}
  Orbit (Disc 2) (Bonus): {hold: disc fragment without an accepted set, regions: [USA], authority: {source: redump, entry_name: Orbit (Disc 2) (Bonus)}}
migration_review:
  source: deferred-discs-v1
  default_release: Orbit (Disc 1)
  reasons:
    - 'default_release: "Orbit (Disc 1)" has no playable release'
    - 'entry "Orbit (Disc 1)": disc fragment without an accepted set'
    - 'entry "Orbit (Disc 2) (Bonus)": disc fragment without an accepted set'
`
	const register = `schema_version: 2
items:
  - disc: Orbit (Disc 1)
    file: {name: one.bin, size: 31, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
  - disc: Orbit (Disc 2) (Bonus)
    file: {name: bonus.bin, size: 32, sha1: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb}
`
	write(game, original)
	write(fp, register)
	card, err := catalogmodel.Decode("Orbit", []byte(original), []byte(register))
	if err != nil {
		t.Fatal(err)
	}
	const review = `platform: Console
disc_sets:
  - game: Orbit
    source_sha256: %s
    confirmed: true
    sets:
      - name: Orbit (USA)
        expected_discs: 2
        discs:
          - {number: 1, disc: Orbit (Disc 1)}
          - {number: 2, disc: Orbit (Disc 2) (Bonus), optional: true}
`
	body := fmt.Sprintf(review, dat.MigrationSource(card))
	args := []string{"catalog", "disc-apply", "--platform", "Console", "--data-root", root, "--reviewed", form}
	reject := func(tail ...string) {
		t.Helper()
		if code, out := commandOutput(t, append(args, tail...)...); code != 2 {
			t.Fatal(tail, code, out)
		}
	}
	write(form, body)
	for _, tail := range [][]string{{"--template"}, {"--decisions", form}, {"--reviewed", form}, {"--apply"}, {"--revision", "x"}, {"--apply", "--revision", "stale"}} {
		reject(tail...)
	}
	write(form, strings.Replace(body, "confirmed: true", "confirmed: false", 1))
	reject()
	write(form, fmt.Sprintf(review, strings.Repeat("0", 64)))
	reject()
	write(form, body)
	run := func(dst any, args ...string) {
		t.Helper()
		code, out := commandOutput(t, append(args, "--json")...)
		if code != 0 || json.Unmarshal([]byte(out), dst) != nil {
			t.Fatal(args, code, out)
		}
	}
	var plan catalogfold.DiscEditReport
	run(&plan, args...)
	if plan.Revision == "" || plan.Published || plan.Sets != 1 || plan.Deferred != 1 || len(plan.Cards) != 1 || plan.Cards[0] != "Orbit" {
		t.Fatal(plan)
	}
	write(form, body+"# changed\n")
	reject("--apply", "--revision", plan.Revision)
	if read(game) != original || read(fp) != register {
		t.Fatal("preview or rejected input mutated metadata")
	}
	write(form, body)
	var pub catalogfold.DiscEditReport
	run(&pub, append(args, "--apply", "--revision", plan.Revision)...)
	if !pub.Published || pub.ID == "" || pub.Revision != plan.Revision {
		t.Fatal(pub)
	}
	after := read(game)
	if strings.Contains(after, "migration_review:") || !strings.Contains(after, "optional: true") {
		t.Fatal(after)
	}
	reject("--apply", "--revision", plan.Revision)
	if err := os.Remove(form); err != nil {
		t.Fatal(err)
	}
	id := pub.ID
	for _, step := range []struct{ action, want string }{{"undo", original}, {"redo", after}} {
		cmd := []string{"catalog", "history", step.action, id, "--data-root", root}
		var entry catalogfold.HistoryEntry
		run(&entry, cmd...)
		if !entry.Eligible || entry.Revision == "" || entry.BeforeSchema != 2 || entry.CatalogSchema != 2 {
			t.Fatal(entry)
		}
		var reversal catalogfold.ReverseResult
		run(&reversal, append(cmd, "--apply", "--revision", entry.Revision)...)
		if !reversal.Published || reversal.ID == "" || reversal.Reverses != id || read(game) != step.want || read(fp) != register {
			t.Fatal(reversal)
		}
		id = reversal.ID
	}
}
