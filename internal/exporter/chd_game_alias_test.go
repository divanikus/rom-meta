package exporter

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCHDGameAliases(t *testing.T) {
	for _, test := range []struct {
		name, aliases, other, want, basis string
	}{
		{"alias", "aliases: [Local Adventure]\n", "", "matched", "Canonical Adventure (USA)"},
		{"alternate title", "alternate_titles: [Local Adventure]\n", "", "matched", "Canonical Adventure (USA)"},
		{"complete game alias", "aliases: ['Local Adventure (USA)']\n", "", "matched", "Canonical Adventure (USA)"},
		{"unknown", "", "", "unmatched", ""},
		{"shared alias", "aliases: [Local Adventure]\n", "title: Other\naliases: [Local Adventure]\nreleases:\n  Other (USA): {}\n", "ambiguous", ""},
		{"canonical collision", "aliases: [Local Adventure]\n", "title: Local Adventure\nreleases:\n  Different (USA): {}\n", "ambiguous", ""},
		{"exact release wins", "aliases: [Local Adventure]\n", "title: Other\nreleases:\n  Local Adventure (USA): {}\n", "matched", "Local Adventure (USA)"},
		{"exact release alias", "", "title: Other\nreleases:\n  Other (USA):\n    aliases: ['Local Adventure (USA)']\n", "matched", "Other (USA)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			options, _, _ := fixture(t)
			const release = "Canonical Adventure (USA)"
			card := addPlatform(t, options, "3do", release, []byte("raw track"), "Track.bin")
			put(t, filepath.Join(card, "game.yaml"), []byte("title: Canonical Adventure\n"+test.aliases+"releases:\n  "+release+": {}\n"))
			if test.other != "" {
				put(t, filepath.Join(filepath.Dir(card), "Other", "game.yaml"), []byte(test.other))
			}
			const name = "Local Adventure (USA).chd"
			put(t, filepath.Join(options.ROMRoot, name), syntheticCHD())
			input, err := ObserveInput(options.ROMRoot, "3do", name)
			if err != nil {
				t.Fatal(err)
			}
			catalog, err := NewLookupCatalog(options.DataRoot, "")
			if err != nil {
				t.Fatal(err)
			}
			for pass := range 2 {
				resolver, err := catalog.Open("3DO Interactive Multiplayer")
				if err != nil {
					t.Fatal(err)
				}
				if pass == 1 && resolver.IndexStats.Cached != resolver.IndexStats.Games {
					t.Fatalf("alias test did not reuse the index: %+v", resolver.IndexStats)
				}
				for _, allow := range []bool{false, true} {
					plan, err := resolver.ResolveBindings([]ObservedInput{input}, allow)
					if err != nil {
						t.Fatal(err)
					}
					record := plan.Records[0]
					if !allow {
						if record.Status != "unsupported" || record.Game != "" {
							t.Fatalf("game binding disabled: %+v", record)
						}
						continue
					}
					if record.Status != test.want || record.MetadataRelease != test.basis || record.Release != "" || record.Payload != nil || record.SHA1 != "" || record.ROM != name {
						t.Fatalf("want %s with basis %q, got %+v", test.want, test.basis, record)
					}
					if test.want == "matched" && (record.MatchedBy != "game-name" || !strings.Contains(strings.Join(record.Warnings, " "), "verification")) {
						t.Fatalf("expected unverified game-only evidence: %+v", record)
					}
				}
			}
		})
	}
}
