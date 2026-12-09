package main

import (
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/store"
)

func TestFetchPlanRequiresOneMediaJob(t *testing.T) {
	root := t.TempDir()
	if _, err := store.Init(root, store.InitOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--type", "artwork", "--source", "launchbox,igdb"},
		{"--type", "metadata", "--source", "igdb"},
	} {
		command := append([]string{"--data-root", root, "--plan", filepath.Join(root, "plan.jsonl")}, args...)
		if err := runFetch(command); err == nil || !strings.Contains(err.Error(), "--plan requires") {
			t.Fatalf("ambiguous or unsupported plan %v: %v", args, err)
		}
	}
}

func TestFetchAcceptsCommaSeparatedSelections(t *testing.T) {
	for _, args := range [][]string{
		{"--type", "artwork, ", "--source", "launchbox, igdb"},
		{"--type=artwork,", "--source=launchbox,igdb"},
	} {
		root := t.TempDir()
		if _, err := store.Init(root, store.InitOptions{}); err != nil {
			t.Fatal(err)
		}
		command := append([]string{"--data-root", root}, args...)
		if err := runFetch(command); err != nil {
			t.Fatalf("comma selections rejected: %v", err)
		}
	}
}
