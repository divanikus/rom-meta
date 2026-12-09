package exporter

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

func (fp fingerprint) targetName() string {
	if fp.variant != "" {
		return fp.variant
	}
	return fp.release
}
func (fp fingerprint) targetKey() string {
	return fp.game.path + "\x00" + fp.edition + "\x00" + fp.release + "\x00" + fp.variant
}

func translationInput(record *Record) bool {
	name := strings.ToLower(record.ROM + "/" + record.Member)
	return strings.Contains("/"+name, "/translations/") || strings.Contains(name, "[t-") || strings.Contains(name, "[t+")
}

func attachFingerprintRecord(root string, fp fingerprint, record *Record, profile Profile, system string) error {
	if fp.game.native {
		if err := loadGameDocument(root, fp.game); err != nil {
			return err
		}
		projected, err := nativeGame(fp.game, fp.edition, fp.release, fp.variant)
		if err != nil {
			return err
		}
		fp.game = projected
	}
	if fp.variant == "" {
		return attachRecord(root, fp.game, fp.release, record, profile, system)
	}
	g := fp.game
	if g.root == nil {
		doc, digest, err := lookupDocument(root, filepath.Join(g.path, "game.yaml"))
		if err != nil {
			return err
		}
		if digest != g.documentDigest {
			return fmt.Errorf("catalog changed behind cached lookup index; review and restart API")
		}
		g.root = doc
	}
	chain, base, byName, err := catalogmodel.SelectedVariants(g.root, fp.variant, g.owners != nil)
	if err != nil {
		return err
	}
	if err := attachRecord(root, g, base, record, profile, system); err != nil {
		return err
	}
	record.Release, record.Variant = "", fp.variant
	selected := byName[fp.variant]
	info := &VariantInfo{Title: selected.Title, Kind: selected.Kind, BasedOn: selected.BasedOn, Chain: chain, Group: selected.Group, Version: selected.Version}
	for _, owner := range chain[1:] {
		info.Ancestors = append(info.Ancestors, byName[owner])
	}
	record.VariantInfo = info
	selection := "base"
	if base == "" {
		selection = "game"
	}
	for key, value := range record.Fields {
		if key != "title" {
			if value.FromRelease == "" {
				value.FromRelease = record.MetadataRelease
			}
			if value.Selection == "" {
				value.Selection = selection
			}
			record.Fields[key] = value
		}
	}
	for role, media := range record.Media {
		if media.FromRelease == "" {
			media.FromRelease = record.MetadataRelease
		}
		if media.Selection == "" {
			media.Selection = selection
		}
		record.Media[role] = media
	}
	// Apply parent overrides first, then the closest child's explicit values.
	for i := len(chain) - 1; i >= 0; i-- {
		owner := chain[i]
		variant := catalogyaml.Value(catalogyaml.Value(g.root, "variants"), owner)
		for _, key := range []string{"description", "release_date", "developer", "publisher", "genres", "players"} {
			rule := profile.Selection.Fields[key]
			if key == "description" {
				rule = profile.Selection.Description
			}
			values := fieldCandidates(variant, key, "local", rule)
			if value, ok := bestFieldCandidate(values); ok {
				record.Fields[key] = Value{Value: value.text, Language: value.language, Source: "local", Selection: "variant", FromVariant: owner}
			}
		}
		baseRegions := catalogyaml.Strings(catalogyaml.Value(catalogyaml.Value(catalogyaml.Value(g.root, "releases"), record.MetadataRelease), "regions"))
		if len(baseRegions) == 0 {
			baseRegions = g.discRegions
		}
		media, warnings, err := resolveMedia(root, g, owner, record.ROM, profile, true, system, baseRegions, []string{owner})
		if err != nil {
			return err
		}
		for role, asset := range media {
			asset.FromRelease, asset.FromVariant, asset.Selection = "", owner, "variant"
			record.Media[role] = asset
		}
		for _, warning := range warnings {
			if !strings.HasPrefix(warning, "no eligible local ") {
				record.Warnings = append(record.Warnings, warning)
			}
		}
	}
	if fallback := g.displayDefault; fallback != nil {
		if err := fillVariantDefault(root, fallback, record, profile, system); err != nil {
			return err
		}
	}
	var title string
	for _, owner := range chain {
		variant := catalogyaml.Value(catalogyaml.Value(g.root, "variants"), owner)
		if title == "" {
			title = field(variant, "title")
		}
		if len(info.Languages) == 0 {
			info.Languages = catalogyaml.Strings(catalogyaml.Value(variant, "languages"))
		}
	}
	if title == "" {
		title = fp.variant
	}
	context := &TitleContext{Release: fp.variant, Languages: info.Languages}
	if record.TitleContext != nil {
		context.Regions = record.TitleContext.Regions
	}
	context.Regional = cleanRegionalTitle(title, context, nil)
	// Input language belongs to the derivative, not to its untranslated base.
	context.Languages = sortedTitleValues(info.Languages)
	if info.Version != "" {
		context.Revision = "Version " + info.Version
	}
	record.TitleContext = context
	record.Fields["title"] = Value{Value: context.Regional, Source: "variant", FromVariant: fp.variant}
	filtered := record.Warnings[:0]
	for _, warning := range record.Warnings {
		if strings.HasPrefix(warning, "no eligible local ") {
			role := strings.TrimPrefix(warning, "no eligible local ")
			if _, exists := record.Media[role]; exists {
				continue
			}
		}
		filtered = append(filtered, warning)
	}
	record.Warnings = filtered
	return nil
}

// fillVariantDefault supplements a migrated game-only variant after all
// explicit and game-wide choices. Only the borrowed values carry a donor.
// The native snapshot verifier still sees an unqualified variant.
func fillVariantDefault(root string, g *game, r *Record, profile Profile, system string) error {
	basis := catalogyaml.DefaultRelease(g.root)
	for key, v := range resolveFields(g, basis, profile) {
		if _, ok := r.Fields[key]; ok || key == "title" {
			continue
		}
		v.Selection = "game"
		if v.FromRelease == "" {
			v.FromRelease = basis
		}
		r.Fields[key] = v
	}
	profile.Selection.Media = maps.Clone(profile.Selection.Media)
	for role := range r.Media {
		delete(profile.Selection.Media, role)
	}
	media, _, err := resolveMedia(root, g, basis, r.ROM, profile, false, system)
	if err != nil {
		return err
	}
	for role, asset := range media {
		asset.Selection = "game"
		if asset.FromRelease == "" {
			asset.FromRelease = basis
		}
		r.Media[role] = asset
	}
	return nil
}

func sameVariantEdition(a, b Record) bool {
	if a.Variant == "" && b.Variant == "" {
		return true
	}
	if a.Variant == b.Variant {
		return true
	}
	familyA, nA, _ := discEdition(a.Variant)
	familyB, nB, _ := discEdition(b.Variant)
	if nA <= 0 || nB <= 0 || familyA != familyB || a.VariantInfo == nil || b.VariantInfo == nil {
		return false
	}
	x, y := a.VariantInfo, b.VariantInfo
	return x.Kind == y.Kind && x.Group == y.Group && x.Version == y.Version && strings.Join(x.Languages, "\x00") == strings.Join(y.Languages, "\x00")
}
