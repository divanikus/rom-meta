package exporter

import (
	"context"
	"fmt"
	"path/filepath"

	"gopkg.in/yaml.v3"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
)

// CatalogPreview is a metadata projection, never a ROM match or native merge plan.
// Media descriptors are selected without opening their payloads.
type CatalogPreview struct {
	AddonFor     string                 `json:"addon_for,omitempty"`
	Edition      string                 `json:"edition,omitempty"`
	Release      string                 `json:"release,omitempty"`
	Variant      string                 `json:"variant,omitempty"`
	Fields       map[string]Value       `json:"fields"`
	Media        map[string]Media       `json:"media"`
	Warnings     []string               `json:"warnings,omitempty"`
	MediaReasons map[string]MediaReason `json:"media_reasons,omitempty"`
	record       Record
}

// PreviewCatalog reuses export selection for one already-read catalog document.
// An absent edition uses the declared default or the sole release. Multiple
// releases without a default remain game-scoped instead of guessing an edition.
func PreviewCatalog(ctx context.Context, root, gamePath string, node *yaml.Node, profile Profile, release, variant string) (CatalogPreview, error) {
	return PreviewCatalogEdition(ctx, root, gamePath, node, profile, "", release, variant)
}

// PreviewCatalogEdition uses qualified native keys. An unqualified release
// must be unique, even when one edition is marked as the display default.
func PreviewCatalogEdition(ctx context.Context, root, gamePath string, node *yaml.Node, profile Profile, edition, release, variant string) (CatalogPreview, error) {
	if err := ctx.Err(); err != nil {
		return CatalogPreview{}, err
	}
	if release != "" && variant != "" {
		return CatalogPreview{}, fmt.Errorf("choose a release or a variant")
	}
	var err error
	root, err = realPath(root)
	if err != nil {
		return CatalogPreview{}, err
	}
	gamePath, err = realPath(gamePath)
	if err != nil {
		return CatalogPreview{}, err
	}
	if !within(root, gamePath) {
		return CatalogPreview{}, fmt.Errorf("game path escapes catalog root")
	}
	version, err := catalogschema.ExplicitNodeVersion(node)
	if err != nil {
		return CatalogPreview{}, err
	}
	g := &game{path: gamePath, name: field(node, "title"), root: node, context: ctx, media: &mediaInventory{}, mediaReasons: map[string]MediaReason{}}
	var addonFor string
	if version == 2 {
		data, err := yaml.Marshal(node)
		if err != nil {
			return CatalogPreview{}, err
		}
		c, err := cm.Decode(filepath.Base(gamePath), data, nil)
		if err != nil {
			return CatalogPreview{}, err
		}
		if c.Game.AddonFor != nil {
			addonFor = c.Game.AddonFor.Card
		}
		edition, err = selectionEdition(c, edition, release, variant)
		if err != nil {
			return CatalogPreview{}, err
		}
		g, err = projectNativeGame(g, c, edition, release, variant)
		if err != nil {
			return CatalogPreview{}, err
		}
		node = g.root
	} else if edition != "" {
		return CatalogPreview{}, fmt.Errorf("edition requires a native card")
	}
	releases := catalogyaml.Value(node, "releases")
	if variant == "" && release == "" {
		release = field(node, "default_release")
		if release == "" && !g.deferDefault && releases != nil && len(releases.Content) == 2 {
			release = releases.Content[0].Value
		}
	}
	if release != "" && catalogyaml.Value(releases, release) == nil {
		return CatalogPreview{}, fmt.Errorf("unknown release: %s", release)
	}
	if variant != "" && catalogyaml.Value(catalogyaml.Value(node, "variants"), variant) == nil {
		return CatalogPreview{}, fmt.Errorf("unknown variant: %s", variant)
	}
	if g.name == "" {
		g.name = filepath.Base(gamePath)
	}
	record := Record{}
	if release == "" && variant == "" {
		// Do not borrow artwork from the export policy's preferred set
		// when the browser deliberately left the release unselected.
		if edition != "" {
			g.discOwners = nil
		} else if len(g.discOwners) > 0 {
			g.discRegions = catalogyaml.Strings(catalogyaml.Value(node, "regions"))
		}
		err = attachMetadataRecord(root, g, "", "", &record, profile, "")
	} else {
		err = attachFingerprintRecord(root, fingerprint{game: g, release: release, variant: variant}, &record, profile, "")
	}
	if err != nil {
		return CatalogPreview{}, err
	}
	if record.TitleContext != nil {
		// Only the catalog edition is known. Input labels and cross-input duplicate
		// disambiguation are deliberately left to real export with supplied ROMs.
		record.Status = "matched"
		record.Fields["title"] = renderExportTitle(record, profile.Titles, profile.Titles.Mode, nil, false)
	}
	reasons := map[string]MediaReason{}
	for role, asset := range record.Media {
		if reason, ok := g.mediaReasons[mediaReasonKey(role, asset.SourcePath)]; ok {
			reasons[role] = reason
		}
		asset.OutputPath = ""
		record.Media[role] = asset
	}
	if exportExcluded(filepath.Base(filepath.Dir(gamePath))) {
		record.Warnings = append(record.Warnings, "This platform is excluded from frontend export; metadata inspection remains available.")
	}
	if release == "" && variant == "" {
		if releases == nil || len(releases.Content) == 0 {
			record.Warnings = append(record.Warnings, "No releases registered: showing game-level selection.")
		} else {
			record.Warnings = append(record.Warnings, "No default release: choose an edition to inspect release-specific selection.")
		}
	}
	if err := ctx.Err(); err != nil {
		return CatalogPreview{}, err
	}
	if addonFor != "" {
		record.Warnings = append(record.Warnings, "Add-on for "+addonFor+". Inventory only. No game launch will be exported.")
	}
	return CatalogPreview{AddonFor: addonFor, Edition: edition, Release: record.MetadataRelease, Variant: record.Variant, Fields: record.Fields, Media: record.Media, Warnings: record.Warnings, MediaReasons: reasons, record: record}, nil
}

// PreferredCatalogRelease previews region policy over catalog editions only.
// The CLI separately ranks the actual available ROMs; an explicit Edition wins.
func PreferredCatalogRelease(node *yaml.Node, profile Profile) (string, error) {
	best := ""
	var rank []int
	err := catalogyaml.Mapping(catalogyaml.Value(node, "releases"), func(name string, _ *yaml.Node) error {
		candidate := versionRank(Record{Release: name, TitleContext: releaseTitleContext(node, name)}, profile.LaunchBox)
		if best == "" || lessRank(candidate, rank) || !lessRank(rank, candidate) && name < best {
			best, rank = name, candidate
		}
		return nil
	})
	return best, err
}
