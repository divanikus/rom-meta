package exporter

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDeclaredDiscSetBindsCompanionFromAnotherCard(t *testing.T) {
	options, _, _ := fixture(t)
	const platform = "3DO Interactive Multiplayer"
	const first = "Example (USA) (Disc 1) (Key)"
	const second = "Example (USA) (Disc 2) (Companion)"
	const release = "Companion Hardware Release"
	const leadDoc = "title: Example package\nreleases:\n  " + first + ": {}\n"
	const set = "disc_sets:\n  Example (USA):\n    discs:\n" +
		"    - number: 1\n      preferred: " + first + "\n" +
		"    - number: 2\n      card: Companion Card\n      preferred: " + release + "\n"

	card := addPlatform(t, options, "3do", first, []byte("raw track"), "Example.bin")
	companion := filepath.Join(filepath.Dir(card), "Companion Card")
	alternate := filepath.Join(filepath.Dir(card), "Unrelated Card")
	put(t, filepath.Join(companion, "game.yaml"), []byte("title: Companion\nreleases:\n  "+release+":\n    aliases: [\""+second+"\", \"A Companion\"]\n"))
	for dir, members := range map[string][]string{
		"Numbered":  {first, second},
		"Name sort": {first, "A Companion"},
	} {
		for _, name := range members {
			put(t, filepath.Join(options.ROMRoot, dir, name+".chd"), syntheticCHD())
		}
	}
	put(t, filepath.Join(options.ROMRoot, second+".chd"), syntheticCHD())

	for _, tc := range []struct {
		name, declaration, want string
		collision               bool
	}{
		{"complete", set, "matched", false},
		{"wrong card", strings.ReplaceAll(set, "Companion Card", "Unknown Card"), "ambiguous", false},
		{"wrong key", strings.ReplaceAll(set, release, "Wrong Release"), "ambiguous", false},
		{"alias collision", set, "ambiguous", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, filepath.Join(card, "game.yaml"), []byte(leadDoc+tc.declaration))
			if tc.collision {
				put(t, filepath.Join(alternate, "game.yaml"), []byte("title: Unrelated\nreleases:\n  Other: {aliases: ['"+second+"', 'A Companion']}\n"))
			}
			catalog, err := NewLookupCatalog(options.DataRoot, "")
			if err != nil {
				t.Fatal(err)
			}
			resolver, err := catalog.Open(platform)
			if err != nil {
				t.Fatal(err)
			}
			disc, err := ObserveInput(options.ROMRoot, "3do", "Numbered")
			if err != nil {
				t.Fatal(err)
			}
			folder, err := ObserveCatalogInput(options.ROMRoot, "Name sort")
			if err != nil {
				t.Fatal(err)
			}
			for _, observed := range []ObservedInput{disc, folder} {
				plan, err := resolver.ResolveBindings([]ObservedInput{observed}, true)
				if err != nil {
					t.Fatal(err)
				}
				record := plan.Records[0]
				if tc.want == "matched" {
					if record.Status != "matched" || record.GameTitle != "Example package" ||
						record.MetadataRelease != first || record.Release != "" ||
						!strings.Contains(record.Reason, "declared disc set") {
						t.Fatalf("wrong package metadata: %+v", record)
					}
				} else if record.Status == "matched" {
					t.Fatalf("accepted an unresolved companion: %+v", record)
				}
			}
			if tc.name == "complete" {
				single, err := ObserveInput(options.ROMRoot, "3do", second+".chd")
				if err != nil {
					t.Fatal(err)
				}
				plan, err := resolver.ResolveBindings([]ObservedInput{single}, true)
				if err != nil || plan.Records[0].Status != "matched" ||
					plan.Records[0].Game != "platforms/"+platform+"/Companion Card" || plan.Records[0].MetadataRelease != release {
					t.Fatal("standalone companion lost its original metadata", plan, err)
				}
			}
		})
	}
}
