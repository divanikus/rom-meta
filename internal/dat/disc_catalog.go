package dat

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
)

// planImportedDiscSets overlays the same merged cards the writer will publish.
// Looking at the entire edition prevents incremental DATs from inventing a set
// from a prefix. Unchanged cards are read once and written only for additions.
func planImportedDiscSets(path string, plan Plan, bundles []gameBundle, options ImportOptions, merge platformMerge) (DiscSetReport, map[string]string, error) {
	if isArcadePlan(plan) {
		return DiscSetReport{Scope: "Arcade dependency sets are outside optical inference"}, nil, nil
	}
	eligible := strings.EqualFold(authorityKey(plan), "redump")
	if !eligible {
		var err error
		_, eligible, _, err = discPlatformScope(path)
		if err != nil {
			return DiscSetReport{}, nil, err
		}
	}
	if !eligible {
		return DiscSetReport{Scope: "No optical DAT authority or optical layout", Skipped: plan.GameCount}, nil, nil
	}
	docs := map[string]string{}
	incoming := map[string]map[string]bool{}
	for _, bundle := range coalesceReconciledBundles(bundles, merge) {
		folder := merge.existingFolder(bundle.Folder)
		data, err := importedGameDocument(path, folder, plan, bundle, options)
		if err != nil {
			return DiscSetReport{}, nil, err
		}
		docs[folder] = data
		keys := map[string]bool{}
		for _, release := range bundle.Releases {
			keys[safePathName(release.Name)] = true
		}
		incoming[folder] = keys
	}
	report, additions, err := planCatalogDiscSets(path, plan.Version, docs, incoming, false)
	maps.Copy(docs, additions)
	return report, docs, err
}

func planCatalogDiscSets(path, revision string, overlay map[string]string, incoming map[string]map[string]bool, redumpOnly bool) (DiscSetReport, map[string]string, error) {
	cards := map[string]*catalogyaml.Document{}
	entries, err := catalogfs.ReadDir(path)
	if err != nil && !os.IsNotExist(err) {
		return DiscSetReport{}, nil, err
	}
	for _, entry := range entries {
		folder := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(folder, ".") || catalogrules.IsIgnoredGameFolder(folder) {
			continue
		}
		if _, replaced := overlay[folder]; replaced {
			continue
		}
		data, err := catalogfs.ReadFile(filepath.Join(path, folder, "game.yaml"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return DiscSetReport{}, nil, err
		}
		doc, err := catalogyaml.Parse(data)
		if err != nil {
			return DiscSetReport{}, nil, fmt.Errorf("%s: %w", folder, err)
		}
		cards[folder] = doc
	}
	for folder, data := range overlay {
		doc, err := catalogyaml.Parse([]byte(data))
		if err != nil {
			return DiscSetReport{}, nil, fmt.Errorf("%s: %w", folder, err)
		}
		cards[folder] = doc
	}
	report, changed, err := inferDiscSets(filepath.Base(path), revision, cards, incoming, redumpOnly)
	if err != nil {
		return report, nil, err
	}
	additions := make(map[string]string, len(changed))
	for folder := range changed {
		data, err := cards[folder].Marshal()
		if err != nil {
			return report, nil, err
		}
		additions[folder] = string(data)
	}
	return report, additions, nil
}

func preserveOpticalLayout(existing []byte, generated string) (string, error) {
	doc, err := catalogyaml.Parse(existing)
	if err != nil {
		return "", err
	}
	layout := catalogyaml.Value(doc.Root(), "rom_layout")
	if !strings.EqualFold(catalogyaml.Scalar(layout), "optical") {
		return generated, nil
	}
	doc, err = catalogyaml.Parse([]byte(generated))
	if err != nil {
		return "", err
	}
	if err := catalogyaml.Set(doc.Root(), "rom_layout", layout); err != nil {
		return "", err
	}
	data, err := doc.Marshal()
	return string(data), err
}

func discPlatformScope(path string) (revision string, eligible bool, reason string, err error) {
	read := func(name string) (*catalogyaml.Document, error) {
		data, err := catalogfs.ReadFile(filepath.Join(path, name))
		if os.IsNotExist(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return catalogyaml.Parse(data)
	}
	catalog, err := read("_catalog.yaml")
	if err != nil {
		return "", false, "", err
	}
	platform, err := read("_platform.yaml")
	if err != nil {
		return "", false, "", err
	}
	generated := catalogyaml.Value(catalog.Root(), "generated_from")
	authority := catalogyaml.Value(platform.Root(), "authority")
	source := firstNonEmpty(catalogyaml.Scalar(catalogyaml.Value(authority, "source")), catalogyaml.Scalar(catalogyaml.Value(generated, "source")))
	layout := catalogyaml.Scalar(catalogyaml.Value(platform.Root(), "rom_layout"))
	revision = catalogyaml.Scalar(catalogyaml.Value(generated, "version"))
	if strings.EqualFold(source, "mame") || strings.EqualFold(filepath.Base(path), "Arcade") {
		return revision, false, "Arcade dependency sets are outside optical inference", nil
	}
	if strings.EqualFold(source, "redump") || strings.EqualFold(layout, "optical") {
		return revision, true, "", nil
	}
	if source == "" {
		return revision, false, "", nil
	}
	return revision, false, "No optical DAT authority or optical layout", nil
}

// BackfillDiscSets plans or publishes one platform at a time using catalog
// authority data only. Callers use the normal catalog writer lock for apply.
func BackfillDiscSets(root, platform string, apply bool, emit func(string, DiscSetReport)) error {
	return BackfillDiscSetsWithStage(root, platform, apply, emit, nil)
}

// BackfillDiscSetsWithStage keeps one independent publication per eligible
// platform. Re-evaluate all declarations in the isolated copy before writing.
func BackfillDiscSetsWithStage(root, platform string, apply bool, emit func(string, DiscSetReport), stage PlatformStage) error {
	platforms := filepath.Join(root, "platforms")
	entries, err := catalogfs.ReadDir(platforms)
	if err != nil {
		return err
	}
	found := false
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || platform != "" && !strings.EqualFold(name, platform) {
			continue
		}
		found = true
		path := filepath.Join(platforms, name)
		revision, eligible, reason, err := discPlatformScope(path)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if !eligible && reason != "" {
			emit(name, DiscSetReport{Scope: reason})
			continue
		}
		if stage != nil {
			var report DiscSetReport
			err = stage(name, func(stageRoot string) error {
				path := filepath.Join(stageRoot, "platforms", name)
				rev, allowed, why, e := discPlatformScope(path)
				if e != nil {
					return e
				}
				if !allowed && why != "" {
					return fmt.Errorf("disc-set scope changed: %s", why)
				}
				var changes map[string]string
				report, changes, e = planCatalogDiscSets(path, rev, nil, nil, !allowed)
				if e != nil {
					return e
				}
				return writeDiscSets(path, changes)
			})
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			emit(name, report)
			continue
		}
		report, changes, err := planCatalogDiscSets(path, revision, nil, nil, !eligible)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if apply && len(changes) > 0 {
			_, err = publishImportedPlatform(path, func(stage string) (int, error) {
				if err := copyPlatformSnapshot(path, stage); err != nil {
					return 0, err
				}
				return len(changes), writeDiscSets(stage, changes)
			}, os.Rename)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		emit(name, report)
	}
	if !found && platform != "" {
		return fmt.Errorf("platform %q not found", platform)
	}
	return nil
}

func writeDiscSets(stage string, changes map[string]string) error {
	for _, folder := range slices.Sorted(maps.Keys(changes)) {
		if err := writeFile(filepath.Join(stage, folder, "game.yaml"), changes[folder]); err != nil {
			return err
		}
	}
	return nil
}
