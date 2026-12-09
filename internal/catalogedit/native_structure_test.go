package catalogedit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestNativeEditionMoveRehomesReleaseReferences(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console", "Orbit")
	if err := os.MkdirAll(filepath.Join(dir, "media", "Plus US"), 0755); err != nil {
		t.Fatal(err)
	}
	game := `schema_version: 2
title: Orbit
default_edition: plus
sources:
  catalog:
    matches:
      - targets: [{edition: plus, release: Plus US}]
        target_evidence: {region: USA}
editions:
  original:
    releases: {usa: {}}
  plus:
    title: Orbit Plus
    default_release: Plus US
    sources:
      service:
        status: found
        matches:
          - title: Orbit Plus
          - title: Orbit Plus US
            targets: [{edition: plus, release: Plus US}]
            target_evidence: {note: keep}
    releases:
      Plus US:
        authority: {source: redump, entry_name: Plus US}
        sources:
          service:
            matches: [{title: Owner, targets: [{edition: plus, release: Plus US}]}]
        custom: keep
        legacy_keys: [Older US]
variants:
  fan:
    kind: translation
    based_on: {edition: plus, release: Plus US}
`
	fingerprints := `schema_version: 2
items:
  - edition: plus
    release: Plus US
    file: {name: track1.iso, custom: keep}
  - edition: plus
    release: Plus US
    file: {name: track2.iso}
`
	for key, data := range map[string]string{"game.yaml": game, "fingerprints.yaml": fingerprints} {
		if err := os.WriteFile(filepath.Join(dir, key), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	title, defaultEdition := "Orbit Deluxe", "deluxe"
	p := RegisterPatch{
		Editions:        []EditionEdit{{Name: "deluxe", Title: &title}, {Original: "plus", Delete: true}},
		Releases:        []ReleaseEdit{{OriginalEdition: "plus", Original: "Plus US", Edition: "deluxe", Name: "US Deluxe"}},
		DefaultEdition:  &defaultEdition,
		DefaultReleases: map[string]string{"deluxe": "US Deluxe"},
		Fingerprints:    []FingerprintEdit{{Index: 1, Fields: Patch{"edition": "deluxe", "release": "US Deluxe"}}},
	}
	saved, err := SaveDocuments(root, "Console", "Orbit", Hash([]byte(game)), nil, DocumentEdit{Revision: Hash([]byte(fingerprints)), Patch: p})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Register.EditionTitles) != 2 || saved.Register.EditionTitles["deluxe"] != title {
		t.Fatalf("edition titles %+v", saved.Register.EditionTitles)
	}
	if blank, ok := saved.Register.EditionTitles["original"]; !ok || blank != "" {
		t.Fatalf("untitled edition missing from %+v", saved.Register.EditionTitles)
	}
	c, err := cm.Decode("Orbit", []byte(saved.Card.YAML), []byte(saved.Register.YAML))
	if err != nil {
		t.Fatal(err)
	}
	expected := cm.Target{Edition: "deluxe", Release: "US Deluxe"}
	edition := c.Game.Editions["deluxe"]
	release := edition.Releases["US Deluxe"]
	if c.Game.DefaultEdition != "deluxe" || edition.DefaultRelease != "US Deluxe" || c.Game.Editions["plus"] != nil {
		t.Fatal(saved.Card.YAML)
	}
	for _, key := range []string{"Plus US", "Older US", "US Deluxe"} {
		if got, ok := c.Game.ResolveTarget(key); !ok || got != expected {
			t.Fatalf("key %q resolves to %+v", key, got)
		}
	}
	if release.Authority["entry_name"].Value != "Plus US" || release.Extra["custom"].Value != "keep" ||
		c.Game.Sources["catalog"].Matches[0].Targets[0] != expected {
		t.Fatal(saved.Card.YAML)
	}
	src := release.Sources["service"]
	if len(src.Matches) != 3 || src.Extra["status"].Value != "found" ||
		src.Matches[0].Targets[0] != expected || len(src.Matches[1].Targets) != 0 ||
		src.Matches[2].Targets[0] != expected || src.Matches[2].TargetEvidence["note"].Value != "keep" {
		t.Fatal(saved.Card.YAML)
	}
	if b := c.Game.Variants["fan"].BasedOn; b.Edition != expected.Edition || b.Release != expected.Release {
		t.Fatal(saved.Card.YAML)
	}
	for _, item := range c.Fingerprints.Items {
		if item.Edition != expected.Edition || item.Release != expected.Release {
			t.Fatal(saved.Register.YAML)
		}
	}
	if !strings.Contains(saved.Register.YAML, "custom: keep") {
		t.Fatal(saved.Register.YAML)
	}
	if _, err := os.Stat(filepath.Join(dir, "media", "Plus US")); err != nil {
		t.Fatal(err)
	}
}

func TestNativeRenameFollowsEditionDefault(t *testing.T) {
	game := strings.Replace(nativeEditorGame, "    title: Orbit Plus", "    default_release: usa\n    title: Orbit Plus", 1)
	p := RegisterPatch{Releases: []ReleaseEdit{{Edition: "plus", Original: "usa", Name: "rev1"}}}
	next, fingerprints, err := ApplyRegister([]byte(game), []byte(nativeEditorFP), p)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := InspectRegister(next, fingerprints)
	if err != nil {
		t.Fatal(err)
	}
	if reg.DefaultReleases["plus"] != "rev1" || reg.Releases[0].Name != "usa" ||
		reg.Fingerprints[0].Fields["release"] != "rev1" || !strings.Contains(reg.YAML, "note: keep") ||
		strings.Contains(string(next), "legacy_keys: [usa]") {
		t.Fatal(string(next), reg.YAML)
	}
}

func TestNativeStructuralEditsRejectAmbiguousAndLostOwners(t *testing.T) {
	game := strings.Replace(nativeEditorGame, "      usa: {title: Plus, custom: keep}", "      usa: {title: Plus, custom: keep}\n      jpn: {}", 1)
	for _, tc := range []struct {
		name, game, want string
		patch            RegisterPatch
	}{
		{
			name: "shared provider",
			game: game,
			want: "provider match covers both",
			patch: RegisterPatch{Releases: []ReleaseEdit{
				{Edition: "original", OriginalEdition: "plus", Original: "usa", Name: "from plus"},
			}},
		},
		{
			name: "MAME snapshot",
			game: strings.Replace(game, "title: Plus, custom: keep", "title: Plus, mame: {}", 1),
			want: "MAME snapshot bindings",
			patch: RegisterPatch{Releases: []ReleaseEdit{
				{Edition: "plus", Original: "usa", Name: "renamed"},
			}},
		},
		{
			name:  "occupied edition",
			game:  game,
			want:  "invalid edition addition",
			patch: RegisterPatch{Editions: []EditionEdit{{Name: "plus"}}},
		},
		{
			name:  "nonempty edition",
			game:  game,
			want:  "remaining releases",
			patch: RegisterPatch{Editions: []EditionEdit{{Original: "plus", Delete: true}}},
		},
		{
			name: "occupied release",
			game: game,
			want: "occupied release",
			patch: RegisterPatch{Releases: []ReleaseEdit{
				{Edition: "plus", Original: "usa", Name: "jpn"},
			}},
		},
		{
			name: "in-use release",
			game: game,
			want: "unknown edition or release",
			patch: RegisterPatch{Releases: []ReleaseEdit{
				{Edition: "plus", Original: "usa", Delete: true},
			}},
		},
		{
			name: "empty edition addition",
			game: game,
			want: "has no releases",
			patch: RegisterPatch{Editions: []EditionEdit{
				{Name: "new"},
			}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ApplyRegister([]byte(tc.game), []byte(nativeEditorFP), tc.patch)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestNativeMoveOneReleaseKeepsSiblingProviderMatch(t *testing.T) {
	game := strings.Replace(nativeEditorGame, "matches: [{title: Imported}]", `status: matched
        matches:
          - title: Imported
            targets: [{edition: plus, release: usa}]
          - title: Kept
            targets: [{edition: plus, release: jpn}]`, 1)
	game = strings.Replace(game, "      usa: {title: Plus, custom: keep}", "      usa: {title: Plus, custom: keep}\n      jpn: {}", 1)
	title := "Local edition title"
	p := RegisterPatch{
		Editions:        []EditionEdit{{Original: "plus", Title: &title}},
		Releases:        []ReleaseEdit{{OriginalEdition: "plus", Original: "usa", Edition: "original", Name: "usa plus"}},
		DefaultReleases: map[string]string{"original": "usa plus", "plus": "jpn"},
	}
	next, fingerprints, err := ApplyRegister([]byte(game), []byte(nativeEditorFP), p)
	if err != nil {
		t.Fatal(err)
	}
	card, err := cm.Decode("Orbit", next, fingerprints)
	if err != nil {
		t.Fatal(err)
	}
	for i, scope := range []struct {
		edition, release string
		src              cm.Source
	}{
		{"plus", "jpn", card.Game.Editions["plus"].Sources["service"]},
		{"original", "usa plus", card.Game.Editions["original"].Releases["usa plus"].Sources["service"]},
	} {
		if len(scope.src.Matches) != 1 || scope.src.Matches[0].Targets[0] != (cm.Target{Edition: scope.edition, Release: scope.release}) ||
			scope.src.Extra["status"].Value != "matched" || card.Game.Editions[scope.edition].DefaultRelease != scope.release {
			t.Fatalf("scope %d: %+v\n%s", i, scope, next)
		}
	}
	row := card.Fingerprints.Items[0]
	if row.Edition != "original" || row.Release != "usa plus" || card.Game.Editions["plus"].Title != title || card.Game.Editions["plus"].Releases["usa"] != nil {
		t.Fatalf("%s\n%s", next, fingerprints)
	}
}

func TestNativeAddEditionAndReleaseWithLiteralKeys(t *testing.T) {
	p := RegisterPatch{
		Editions: []EditionEdit{{Name: "1998"}},
		Releases: []ReleaseEdit{{Edition: "1998", Name: "true"}},
	}
	next, fp, err := ApplyRegister([]byte(nativeEditorGame), []byte(nativeEditorFP), p)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cm.Decode("Orbit", next, fp)
	if err != nil || c.Game.Editions["1998"] == nil || c.Game.Editions["1998"].Releases["true"] == nil {
		t.Fatalf("%v\n%s", err, next)
	}
}
