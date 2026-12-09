package gamelist

import (
	"path/filepath"
	"strings"

	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

func readNativeCards(platform string) (map[string]*card, error) {
	native, err := catalogmodel.ReadNativePlatform(platform)
	if err != nil {
		return nil, err
	}
	cards := make(map[string]*card, len(native))
	for _, owner := range native {
		original, fingerprints := owner.OriginalDocuments()
		doc, err := catalogyaml.Parse(original)
		if err != nil {
			return nil, err
		}
		game := filepath.Join(platform, owner.Folder)
		cards[game] = &card{original: original, doc: doc, media: map[string]asset{},
			native: owner, fingerprints: fingerprints}
	}
	return cards, nil
}

func indexNativeNames(game string, g *catalogmodel.Game, add func(string, target), index map[string][]target) {
	for edition, ed := range g.Editions {
		for release, r := range ed.Releases {
			t := target{game: game, edition: edition, release: release}
			add(release, t)
			for _, name := range r.Aliases {
				add(name, t)
			}
			for _, name := range r.LegacyKeys {
				add(name, t)
			}
			add(r.Authority["entry_name"].Value, t)
		}
	}
	// Recognize competing owners without treating their names as a release.
	// Component and variant names have no legacy fallback.
	for key, disc := range g.Discs {
		t := target{game: game, disc: key}
		addTarget(index, nameKey(key), t)
		for _, name := range disc.LegacyKeys {
			addTarget(index, nameKey(name), t)
		}
		for _, name := range disc.Aliases {
			addTarget(index, nameKey(name), t)
		}
		addTarget(index, nameKey(disc.Authority["entry_name"].Value), t)
	}
	for key, variant := range g.Variants {
		t := target{game: game, variant: key}
		addTarget(index, nameKey(key), t)
		for _, name := range variant.LegacyKeys {
			addTarget(index, nameKey(name), t)
		}
	}
}

func indexNativeHashes(game string, fingerprints catalogmodel.Fingerprints, index map[string][]target, sizes map[target]int64) {
	owner := func(f catalogmodel.Fingerprint) target {
		return target{game: game, edition: f.Edition, release: f.Release, variant: f.Variant}
	}
	counts := map[target]int{}
	for _, f := range fingerprints.Items {
		if f.Disc == "" {
			counts[owner(f)]++
		}
	}
	for _, f := range fingerprints.Items {
		if f.Disc != "" || counts[owner(f)] != 1 {
			continue
		}
		file, evidence := f.Extra["file"], f.Extra["evidence"]
		scope := catalogyaml.Scalar(catalogyaml.Value(&evidence, "scope"))
		if catalogyaml.Value(&file, "kind") != nil || scope != "" && scope != "file" {
			continue
		}
		md5 := strings.ToLower(catalogyaml.Scalar(catalogyaml.Value(&file, "md5")))
		size := catalogyaml.Int64(catalogyaml.Value(&file, "size"))
		if !md5Pattern.MatchString(md5) || size <= 0 {
			continue
		}
		t := owner(f)
		addTarget(index, md5, t)
		sizes[t] = size
	}
}

// Keep a registered observation on its existing owner when refreshed
// evidence would move it, including when the new match is on another card.
func indexNativeObservations(game, source, origin string, g *catalogmodel.Game, prior map[string][]target) {
	for _, m := range g.Sources[source].Matches {
		if m.Extra["importer"].Value != "es-de" || m.Extra["source_file"].Value != origin {
			continue
		}
		launch := m.Extra["source_path"].Value
		t := target{game: game}
		if len(m.Targets) == 1 {
			owner := m.Targets[0]
			t.edition, t.release, t.disc, t.variant = owner.Edition, owner.Release, owner.Disc, owner.Variant
		}
		prior[launch] = append(prior[launch], t)
	}
}
