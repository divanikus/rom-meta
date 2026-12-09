package catalogfold

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
)

func TestReversalValidatesCompanionsAgainstResult(t *testing.T) {
	const main = "title: Example\nreleases: {Start: {}}\n"
	const outgoing = "disc_sets:\n  Complete:\n    discs:\n      - {number: 1, preferred: Start}\n      - {number: 2, card: Bonus, preferred: Second, alternatives: [Alt]}\n"
	const bonus = "title: Bonus\nreleases: {Second: {}, Alt: {}}\n"
	const friend = "title: Friend\nreleases: {First: {}}\ndisc_sets:\n  Other:\n    discs:\n      - {number: 1, preferred: First}\n      - {number: 2, card: Main, preferred: Start}\n"
	for _, tc := range []struct {
		name, game, companion, external, want string
		packed                                bool
	}{
		{"loose", main + outgoing, bonus, friend, "", false},
		{"packed", main + outgoing, bonus, friend, "", true},
		{"missing companion", main + outgoing, "", friend, "Bonus/game.yaml", false},
		{"missing alternative", main + outgoing, "title: Bonus\nreleases: {Second: {}}\n", friend, "Alt", true},
		{"missing incoming release", main, bonus, strings.Replace(friend, "preferred: Start", "preferred: Former", 1), "Friend/game.yaml", false},
		{"removed incoming target", main, bonus, strings.Replace(friend, "card: Main", "card: Former", 1), "Former/game.yaml", false},
		{"case alias", main, bonus, strings.Replace(friend, "card: Main", "card: main", 1), "main/game.yaml", false},
		{"correct target restored", main + outgoing, bonus, "title: Draft\nreleases: {Draft: {}}\ndisc_sets: {Broken: {}}\n", "", false},
		{"unrelated syntax error", main, bonus, "draft: [", "", false},
		{"competing owner", main, bonus, "title: Friend\nreleases: {Start: {}}\n", "Friend/game.yaml", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := t.TempDir()
			staged := filepath.Join(prefix, "stage", "platforms", "Console")
			live := filepath.Join(prefix, "live", "platforms", "Console")
			writeFoldFile(t, filepath.Join(staged, "Main", "game.yaml"), tc.game)
			// A still-live folder cannot satisfy an incoming reference when
			// that folder is being removed by this reversal.
			writeFoldFile(t, filepath.Join(live, "Former", "game.yaml"), main)
			writeFoldFile(t, filepath.Join(live, "Main", "game.yaml"), "title: Before\nreleases: {Former: {}}\n")
			writeFoldFile(t, filepath.Join(live, "Friend", "game.yaml"), tc.external)
			if tc.companion != "" {
				writeFoldFile(t, filepath.Join(live, "Bonus", "game.yaml"), tc.companion)
			}
			if tc.packed {
				catalogfstest.Pack(t, staged)
				catalogfstest.Pack(t, live)
			}
			err := validateReversal(t.Context(), staged, []string{"Main", "Former"}, live)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestReversalValidatesRestoredDocuments(t *testing.T) {
	const game = "title: Orbit\nreleases: {Orbit: {}}\n"
	const ownership = "sources: {db: {matches: [{releases: [{release: Other}]}]}}\n"
	for _, tc := range []struct{ name, body, fp, want string }{
		{"valid references", game + "extra: {unknown: keep}\n", "items: [{release: Orbit}]\n", ""},
		{"malformed", game + "extra: [", "", "Main/game.yaml"},
		{"invalid variant", game + "variants: {Mod: {kind: hack, based_on: Missing}}\n", "", "Missing"},
		{"wrong default", game + "default_release: Other\n", "", "default_release"},
		{"duplicate key", game + "releases: {Other: {}}\n", "", "duplicate YAML key"},
		{"source ownership", game + ownership, "", "Other"},
		{"unknown fingerprint", game, "items: [{release: Other}]\n", "Main/fingerprints.yaml"},
		{"legacy unknown fingerprint", game, "roms: [{release: Other}]\n", "Other"},
		{"duplicate target", game, "items: [{release: Orbit, variant: Patch}]\n", "exactly one"},
		{"duplicate field", game, "items: [{release: Orbit, release: Other}]\n", "duplicate YAML key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "platforms", "Console")
			writeFoldFile(t, filepath.Join(dir, "Main", "game.yaml"), tc.body)
			if tc.fp != "" {
				writeFoldFile(t, filepath.Join(dir, "Main", "fingerprints.yaml"), tc.fp)
			}
			err := validateReversal(t.Context(), dir, []string{"Main"}, dir)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := validateReversal(ctx, t.TempDir(), []string{"Missing"}, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
