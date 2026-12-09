package exporter

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"rommeta/internal/frontend"
)

func TestLaunchBoxUpdateWithNativeEditionsAndOptionalCompanionDisc(t *testing.T) {
	root := t.TempDir()
	options := Options{
		Target: "launchbox", Platform: "psx",
		DataRoot: filepath.Join(root, "catalog"),
		ROMRoot:  filepath.Join(root, "roms"),
		Out:      filepath.Join(root, "package"),
	}
	platform := filepath.Join(options.DataRoot, "platforms", systems[options.Platform].Platform)
	card := filepath.Join(platform, "Example")
	companion := filepath.Join(platform, "Companion")
	destination := filepath.Join(root, "LaunchBox")
	if err := os.MkdirAll(filepath.Join(destination, "Data", "Platforms"), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(platform, "_platform.yaml"), []byte("name: "+systems[options.Platform].Platform+"\n"))
	put(t, filepath.Join(card, "game.yaml"), []byte(`schema_version: 2
title: Example
default_edition: original
editions:
  original:
    releases:
      usa:
        regions: [USA]
        disc_set:
          discs:
            - {number: 0, card: Companion, disc: extra, role: bonus, optional: true}
            - {number: 1, disc: main}
  plus:
    releases:
      usa: {regions: [USA]}
discs: {main: {}}
`))
	put(t, filepath.Join(companion, "game.yaml"), []byte(`schema_version: 2
title: Companion
editions: {}
discs: {extra: {}}
`))
	main, extra, plus := []byte("main disc"), []byte("companion bonus disc"), []byte("plus edition")
	put(t, filepath.Join(card, "fingerprints.yaml"), []byte(fmt.Sprintf(`schema_version: 2
items:
  - disc: main
    file: {name: main.iso, size: %d, sha1: '%x'}
  - edition: plus
    release: usa
    file: {name: plus.iso, size: %d, sha1: '%x'}
`, len(main), sha1.Sum(main), len(plus), sha1.Sum(plus))))
	put(t, filepath.Join(companion, "fingerprints.yaml"), []byte(fmt.Sprintf(`schema_version: 2
items:
  - disc: extra
    file: {name: extra.iso, size: %d, sha1: '%x'}
`, len(extra), sha1.Sum(extra))))

	playlistDir := filepath.Join(options.ROMRoot, "original.m3u")
	playlist := filepath.Join(playlistDir, "original.m3u")
	plusPath := filepath.Join(options.ROMRoot, "plus.iso")
	put(t, filepath.Join(playlistDir, "main.iso"), main)
	put(t, playlist, []byte("main.iso\n"))

	build := func() (*Plan, *frontend.Plan) {
		t.Helper()
		plan, err := Build(options)
		if err != nil {
			t.Fatal(err)
		}
		library, files, err := DestinationData([]*Plan{plan})
		if err != nil {
			t.Fatal(err)
		}
		source := &frontend.Source{
			Library: library, Files: map[string]frontend.SourceFile{},
			Check: func() error { return CheckInputs(plan) },
		}
		for name, file := range files {
			source.Files[name] = frontend.SourceFile{Data: file.Data, Open: file.Open, SHA256: file.SHA256, Size: file.Size}
		}
		merge, err := frontend.Build(frontend.Options{
			Target: plan.Target, PackageRoot: plan.Out, Destination: destination, Source: source,
		})
		if err != nil {
			t.Fatal(err)
		}
		return plan, merge
	}
	checkChanges := func(merge *frontend.Plan, files int, want map[string]int) {
		t.Helper()
		if len(merge.Conflicts) != 0 || len(merge.Files) != files {
			t.Fatalf("unexpected plan: changes=%+v files=%v conflicts=%v", merge.Changes, merge.Files, merge.Conflicts)
		}
		got := make(map[string]int)
		for _, change := range merge.Changes {
			got[change.Action]++
			wantVersions := 0
			if change.Action == "add" {
				wantVersions = 1
			}
			if change.Versions != wantVersions || change.Playlists != 0 {
				t.Fatalf("unexpected version or playlist counters: %+v", change)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected merge actions: got %v, want %v", got, want)
		}
	}
	read := func(plan *Plan, editions int) launchBoxList {
		t.Helper()
		copy := *plan
		copy.Out = destination
		native := readLaunchBox(t, &copy)
		if len(native.Games) != editions || len(native.Versions) != editions {
			t.Fatalf("expected %d games with one version each: %+v", editions, native)
		}
		return native
	}

	plan, merge := build()
	checkChanges(merge, 1, map[string]int{"add": 1})
	if len(plan.Records) != 1 || plan.Records[0].Edition != "original" {
		t.Fatalf("initial edition: %+v", plan.Records)
	}
	coverage := plan.Records[0].DiscCoverage
	if coverage == nil || !reflect.DeepEqual(coverage.Missing, []DiscPosition{{Number: 0, Card: "Companion", Role: "bonus", Optional: true}}) {
		t.Fatalf("optional companion must be reported missing: %+v", coverage)
	}
	if err := merge.Apply(); err != nil {
		t.Fatal(err)
	}
	first := read(plan, 1)

	playlistBody := []byte("main.iso\nextra.iso\n")
	put(t, filepath.Join(playlistDir, "extra.iso"), extra)
	put(t, playlist, playlistBody)
	put(t, plusPath, plus)
	plan, merge = build()
	checkChanges(merge, 1, map[string]int{"add": 1, "unchanged": 1})
	if len(plan.Records) != 2 || plan.Matched != 2 {
		t.Fatalf("updated editions: %+v", plan.Records)
	}
	for _, record := range plan.Records {
		if record.ROM == "plus.iso" {
			if record.Edition != "plus" || record.MatchedBy != "hash" {
				t.Fatalf("plus payload bound to wrong edition: %+v", record)
			}
			continue
		}
		coverage := record.DiscCoverage
		want := []DiscPosition{{Number: 1, Disc: "main"}, {Number: 0, Card: "Companion", Disc: "extra", Role: "bonus", Optional: true}}
		if record.Edition != "original" || record.MatchedBy != "playlist-hash" || coverage == nil || coverage.Unresolved || len(coverage.Missing) != 0 || !reflect.DeepEqual(coverage.Present, want) {
			t.Fatalf("original edition companion coverage: %+v, %+v", record, coverage)
		}
	}
	if err := merge.Apply(); err != nil {
		t.Fatal(err)
	}
	updated := read(plan, 2)
	gameIDs := map[string]string{}
	for _, game := range updated.Games {
		gameIDs[game.ApplicationPath] = game.ID
	}
	if gameIDs[playlist] == "" || gameIDs[playlist] != first.Games[0].ID || gameIDs[plusPath] == "" || gameIDs[plusPath] == gameIDs[playlist] {
		t.Fatalf("edition game identities: %v", gameIDs)
	}
	versionIDs := map[string]string{}
	for _, version := range updated.Versions {
		if version.GameID != gameIDs[version.ApplicationPath] || version.Section != "Version" || version.ID == "" {
			t.Fatalf("invalid edition version: %+v", version)
		}
		versionIDs[version.ApplicationPath] = version.ID
	}
	if versionIDs[playlist] == "" || versionIDs[playlist] != first.Versions[0].ID || versionIDs[plusPath] == "" || versionIDs[plusPath] == versionIDs[playlist] {
		t.Fatalf("edition version identities: %v", versionIDs)
	}
	body, err := os.ReadFile(playlist)
	if err != nil || !bytes.Equal(body, playlistBody) {
		t.Fatalf("supplied launch playlist changed: %q, %v", body, err)
	}

	plan, merge = build()
	checkChanges(merge, 0, map[string]int{"unchanged": 2})
	for _, group := range plan.LaunchBox.Groups {
		if len(group.Versions) != 1 {
			t.Fatalf("unexpected repeat projection: %+v", group)
		}
		version := group.Versions[0]
		if group.ID != gameIDs[version.Path] || version.ID != versionIDs[version.Path] {
			t.Fatalf("repeat projected different identities: %+v", group)
		}
	}
	if err := merge.Apply(); err != nil {
		t.Fatal(err)
	}
	if repeated := read(plan, 2); !reflect.DeepEqual(repeated, updated) {
		t.Fatalf("repeat changed installed XML records: %+v", repeated)
	}
}
