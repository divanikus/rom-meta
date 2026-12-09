package exporter

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/curation"
	"rommeta/internal/medianames"
	"rommeta/internal/titlematch"
)

type candidate struct {
	text, source, language string
	rank                   []int
	fromRelease, selection string
}

func resolveFields(g *game, release string, profile Profile) map[string]Value {
	result := map[string]Value{}
	title := g.name
	if title == "" {
		title = release
	}
	result["title"] = Value{Value: title, Source: "catalog"}
	releaseNode := catalogyaml.Value(catalogyaml.Value(g.root, "releases"), release)
	for _, key := range []string{"title", "description", "release_date", "developer", "publisher", "genres", "players"} {
		rule := profile.Selection.Fields[key]
		if key == "description" {
			rule = profile.Selection.Description
		}
		var values []candidate
		// Explicit catalog/release fields override automatic provider candidates.
		// The root title identifies the library card; it is not an unconditional
		// export override. Display titles use source priorities, then release policy.
		if key != "title" {
			for _, node := range []*yaml.Node{releaseNode, g.root} {
				values = append(values, fieldCandidates(node, key, "local", rule)...)
			}
		}
		if len(values) == 0 {
			for _, source := range rule.Sources {
				if key == "description" {
					for _, node := range descriptionNodes(g, source, release, rule.Scope) {
						for _, value := range fieldCandidates(node.node, key, source, rule) {
							value.rank = append(value.rank, node.distance)
							value.fromRelease = node.release
							if node.distance > 0 {
								value.selection = "game"
							}
							values = append(values, value)
						}
					}
				} else {
					for _, node := range sourceNodes(g.root, source, release) {
						for _, value := range fieldCandidates(node, key, source, rule) {
							value.fromRelease = field(node, "release")
							values = append(values, value)
						}
					}
				}
			}
		}
		if value, ok := bestFieldCandidate(values); ok {
			// Provider prose can retain XML/HTML entities after acquisition.
			// Decode one display layer; explicit local overrides stay literal.
			if key == "description" && value.source != "local" && !curation.IsManual(value.source) {
				value.text = html.UnescapeString(value.text)
			}
			result[key] = Value{Value: value.text, Source: value.source, Language: value.language, Selection: value.selection, FromRelease: value.fromRelease}
		}
	}
	return result
}

// Keep the first candidate on tied ranks, matching source/release precedence.
func bestFieldCandidate(values []candidate) (candidate, bool) {
	if len(values) == 0 {
		return candidate{}, false
	}
	best := values[0]
	for _, value := range values[1:] {
		if lessRank(value.rank, best.rank) {
			best = value
		}
	}
	return best, true
}

func fieldCandidates(node *yaml.Node, key, source string, rule Rule) []candidate {
	var result []candidate
	add := func(text, language string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		rank := make([]int, 0, len(rule.Order))
		for _, dimension := range rule.Order {
			value := 0
			if dimension == "source" {
				value = position(rule.Sources, source)
			}
			if dimension == "language" {
				value = position(rule.Languages, language)
			}
			if source == "local" && dimension == "source" {
				value = -1
			}
			if value < 0 && !(source == "local" && dimension == "source") {
				return
			}
			rank = append(rank, value)
		}
		result = append(result, candidate{text: text, source: source, language: language, rank: rank})
	}
	if key == "description" {
		descriptions := catalogyaml.Value(node, "descriptions")
		for _, language := range rule.Languages {
			add(field(descriptions, language), language)
		}
		if source == "local" && field(node, "description") != "" {
			result = append([]candidate{{text: field(node, "description"), source: source, rank: []int{-1}}}, result...)
		}
	} else {
		text := field(node, key)
		if key == "genres" {
			text = strings.Join(catalogyaml.Strings(catalogyaml.Value(node, key)), " / ")
		}
		if key == "players" && text == "" {
			text = field(node, "max_players")
		}
		add(text, "")
	}
	return result
}

func sourceNodes(root *yaml.Node, source, release string) []*yaml.Node {
	var result []*yaml.Node
	sourceNode := catalogyaml.Value(catalogyaml.Value(root, "sources"), source)
	_ = catalogyaml.Sequence(catalogyaml.Value(sourceNode, "matches"), func(match *yaml.Node) error {
		scopes := catalogyaml.Strings(catalogyaml.Value(match, "releases"))
		if direct := field(match, "release"); direct != "" {
			scopes = append(scopes, direct)
		}
		_ = catalogyaml.Sequence(catalogyaml.Value(match, "releases"), func(child *yaml.Node) error {
			if child.Kind == yaml.MappingNode {
				scopes = append(scopes, field(child, "release"))
				if field(child, "release") == release {
					result = append(result, child)
				}
			}
			return nil
		})
		if len(scopes) == 0 || position(scopes, release) >= 0 {
			result = append(result, match)
		}
		return nil
	})
	if curation.IsManual(source) {
		// A specific user-authored release refines that variant's whole-game values.
		sort.SliceStable(result, func(i, j int) bool {
			scoped := func(n *yaml.Node) bool {
				return field(n, "release") != "" || len(catalogyaml.Strings(catalogyaml.Value(n, "releases"))) > 0
			}
			return scoped(result[i]) && !scoped(result[j])
		})
	}
	return result
}

func position(list []string, value string) int {
	for i, item := range list {
		if strings.EqualFold(item, value) {
			return i
		}
	}
	return -1
}
func lessRank(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

func regionKey(value string) string {
	value = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, " ", "-")))
	switch value {
	case "north-america", "united-states", "us", "u":
		return "usa"
	case "eu", "eur":
		return "europe"
	case "jp", "jpn":
		return "japan"
	case "":
		return "unspecified"
	}
	return value
}

type mediaCandidate struct {
	path, source, region, language, format string
	rank                                   []int
	variant, fromRelease, fromDisc         string
	style                                  mediaStyle
}

func resolveMedia(root string, g *game, release, rom string, profile Profile, releaseSpecific bool, system string, regionHints ...[]string) (map[string]Media, []string, error) {
	result := map[string]Media{}
	if len(profile.Selection.Media) == 0 {
		return result, nil, nil
	}
	var warnings []string
	mediaRoot := filepath.Join(g.path, "media")
	activeGamelistMedia, err := catalogyaml.GamelistMediaReferences(g.root)
	if err != nil {
		return nil, nil, err
	}
	files, err := g.sourceMedia()
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	for _, file := range files {
		// Native views expose only this edition's unambiguous owner keys.
		if g.owners != nil && file.parent != "." {
			// Disc artwork belongs only to the selected set or exact
			// disc base. Never present it as a variant's own override.
			if len(regionHints) < 2 && g.discOwners[file.parent] != "" {
				paths = append(paths, file.path)
				continue
			}
			owner, ok := g.owners[file.parent]
			if !ok {
				continue
			}
			if len(regionHints) > 1 {
				if owner == release {
					paths = append(paths, file.path)
				}
			} else if owner == "" || catalogyaml.Value(catalogyaml.Value(g.root, "releases"), owner) != nil {
				paths = append(paths, file.path)
			}
			continue
		}
		// Only ordinary registered release folders, never _fold or arbitrary trees.
		if len(regionHints) > 1 {
			if position(regionHints[1], file.parent) >= 0 {
				paths = append(paths, file.path)
			}
		} else if file.parent == "." || catalogyaml.Value(catalogyaml.Value(g.root, "releases"), file.parent) != nil {
			paths = append(paths, file.path)
		}
	}
	releaseNode := catalogyaml.Value(catalogyaml.Value(g.root, "releases"), release)
	regions := catalogyaml.Strings(catalogyaml.Value(releaseNode, "regions"))
	if len(regionHints) > 0 && len(regionHints[0]) > 0 {
		regions = regionHints[0]
	} else if len(regionHints) == 0 && len(regions) == 0 {
		regions = g.discRegions
	}
	// All candidates in a directory share its canonical parent. Resolve that
	// parent once for this selection, then check each selected file with Lstat.
	// This preserves the boundary/symlink checks without traversing the same
	// ancestors again for every artwork role over a network filesystem.
	parents := map[string]string{}
	roleNames := make([]string, 0, len(profile.Selection.Media))
	for role := range profile.Selection.Media {
		roleNames = append(roleNames, role)
	}
	sort.Strings(roleNames)
	for _, role := range roleNames {
		rule := profile.Selection.Media[role]
		mapping := roles[role]
		var styles map[string]mediaStyle
		if rule.Styles != nil {
			styles, err = g.styles()
			if err != nil {
				return nil, nil, err
			}
		}
		override, err := pinnedMedia(root, g, release, rom, profile, releaseSpecific, role, system)
		if err != nil {
			return nil, nil, err
		}
		if override != nil {
			if rule.Styles != nil {
				style := assetStyle(styles, filepath.Join(root, filepath.FromSlash(override.SourcePath)))
				override.Style, override.StyleEvidence, override.SourceType = style.style, style.evidence, style.sourceType
			}
			result[role] = *override
			if g.mediaReasons != nil {
				g.mediaReasons[mediaReasonKey(role, override.SourcePath)] = MediaReason{Summary: "Explicit file choice from the profile.", Details: []string{"This reviewed override takes priority over automatic artwork selection."}}
			}
			warnings = append(warnings, "explicit reviewed "+role+" override: "+override.SourcePath)
			continue
		}
		var candidates []mediaCandidate
		for _, path := range paths {
			parent := filepath.Dir(path)
			fromRelease, fromDisc := "", ""
			if parent != mediaRoot {
				fromRelease = filepath.Base(parent)
				if g.owners != nil {
					fromDisc = g.discOwners[fromRelease]
					if fromDisc != "" {
						fromRelease = release
					} else {
						fromRelease = g.owners[fromRelease]
					}
				}
				if fromRelease != "" && fromRelease != release && rule.Scope != "game" {
					continue
				}
				// Metadata release ownership does not assert dump verification.
				// Game-wide fallback may reuse regions, but not another edition.
				if release != "" && fromRelease != "" && !titlematch.CompatibleSymbols(releaseTitleContext(g.root, release).Regional, releaseTitleContext(g.root, fromRelease).Regional) {
					continue
				}
			}
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
			if ext == "jpeg" {
				ext = "jpg"
			}
			if !supportedMediaFormat(role, ext) || position(rule.Formats, ext) < 0 {
				continue
			}
			stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			variant, parts := medianames.SplitVariant(strings.Split(stem, "."))
			kind := parts[0]
			ordinal := 0
			if dash := strings.LastIndex(kind, "-"); dash >= 0 {
				if number, err := strconv.Atoi(kind[dash+1:]); err == nil {
					ordinal = number
					kind = kind[:dash]
				}
			}
			if kind != mapping.Kind && !(role == "video" && kind == "video") {
				continue
			}
			source, region, language := "local", "unspecified", ""
			if len(parts) > 1 {
				source = strings.ToLower(parts[len(parts)-1])
			}
			if len(parts) > 2 {
				region = regionKey(parts[1])
			}
			if len(parts) > 3 {
				language = strings.ToLower(parts[2])
			}
			if active, managed := activeGamelistMedia[source]; managed || strings.HasPrefix(source, "gamelist.") {
				rel, e := filepath.Rel(g.path, path)
				if e != nil {
					return nil, nil, e
				}
				if !active[filepath.ToSlash(rel)] {
					continue
				}
			}
			sourceRank := position(rule.Sources, source)
			if source == "local" {
				sourceRank = -1
			}
			if sourceRank < 0 && source != "local" {
				continue
			}
			regionRank := rankRegion(rule.Regions, region, regions)
			if regionRank < 0 {
				continue
			}
			languageRank := 0
			if rule.Languages != nil {
				languageRank = position(rule.Languages, language)
				if languageRank < 0 {
					languageRank = position(rule.Languages, "*")
				}
				if languageRank < 0 {
					continue
				}
			}
			style := assetStyle(styles, path)
			if rule.Styles != nil && position(rule.Styles, style.style) < 0 {
				continue
			}
			if rule.Variants != nil && position(rule.Variants, variant) < 0 {
				continue
			}
			scope := 1
			if fromRelease != "" {
				scope = 2
				if fromRelease == release {
					scope = 0
				}
			}
			if g.owners != nil {
				// Prefer an explicit release folder over its physical discs,
				// then edition artwork, siblings and finally the shared root.
				switch {
				case parent == mediaRoot:
					scope = 4
				case fromDisc != "":
					scope = 1
				case scope > 0:
					scope++
				}
			}
			var rank []int
			if position(rule.Order, "scope") < 0 {
				rank = append(rank, scope)
			}
			for _, dimension := range rule.Order {
				switch dimension {
				case "source":
					rank = append(rank, sourceRank)
				case "region":
					rank = append(rank, regionRank)
				case "region-preference":
					rank = append(rank, rankRegionPreference(rule.Regions, region, regionRank))
				case "format":
					rank = append(rank, position(rule.Formats, ext))
				case "language":
					rank = append(rank, languageRank)
				case "style":
					rank = append(rank, position(rule.Styles, style.style))
				case "variant":
					rank = append(rank, position(rule.Variants, variant))
				case "scope":
					rank = append(rank, scope)
				}
			}
			rank = append(rank, ordinal)
			candidates = append(candidates, mediaCandidate{path: path, source: source, region: region, language: language, format: ext, rank: rank, variant: variant, fromRelease: fromRelease, fromDisc: fromDisc, style: style})
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			if lessRank(candidates[i].rank, candidates[j].rank) {
				return true
			}
			if lessRank(candidates[j].rank, candidates[i].rank) {
				return false
			}
			return candidates[i].path < candidates[j].path
		})
		for candidateIndex, candidate := range candidates {
			parent := filepath.Dir(candidate.path)
			realParent, ok := parents[parent]
			if !ok {
				realParent, err = realPath(parent)
				if err != nil {
					if os.IsNotExist(err) {
						continue
					}
					return nil, nil, err
				}
				if !within(root, realParent) {
					return nil, nil, fmt.Errorf("media path escapes catalog root")
				}
				parents[parent] = realParent
			}
			real := filepath.Join(realParent, filepath.Base(candidate.path))
			info, err := catalogfs.Lstat(real)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return nil, nil, err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, nil, fmt.Errorf("media file changed to a symlink")
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				continue
			}
			rel, _ := filepath.Rel(root, real)
			stem := strings.TrimSuffix(rom, filepath.Ext(rom))
			output := filepath.ToSlash(filepath.Join("downloaded_media", system, mapping.Dir, filepath.FromSlash(stem)+"."+candidate.format))
			selected := Media{SourcePath: filepath.ToSlash(rel), OutputPath: output, Source: candidate.source, Region: candidate.region, Language: candidate.language, Size: info.Size()}
			if rule.Styles != nil {
				selected.Style, selected.StyleEvidence, selected.SourceType = candidate.style.style, candidate.style.evidence, candidate.style.sourceType
			}
			if rule.Variants != nil {
				selected.Variant, selected.VariantEvidence = candidate.variant, "filename"
				if candidate.variant == "unknown" {
					selected.VariantEvidence = "unspecified-filename-variant"
				}
			}
			if candidate.fromRelease != "" && (!releaseSpecific || candidate.fromRelease != release) {
				selected.Selection, selected.FromRelease = "game", candidate.fromRelease
			}
			result[role] = selected
			if g.mediaReasons != nil {
				g.mediaReasons[mediaReasonKey(role, selected.SourcePath)] = explainMediaChoice(g.context, root, role, rule, regions, release, candidates, candidateIndex)
			}
			break
		}
		if _, ok := result[role]; !ok {
			warnings = append(warnings, "no eligible local "+role)
		}
	}
	return result, warnings, nil
}

// Region affinity retains the original selector semantics: all regions within
// the same $release tier tie unless the profile explicitly opts into a tie-break.
func rankRegion(list []string, region string, releases []string) int {
	for i, item := range list {
		if item == "*" {
			return i
		}
		if item == "$release" {
			for _, release := range releases {
				if regionKey(release) == region {
					return i
				}
			}
		} else if regionKey(item) == region {
			return i
		}
	}
	return -1
}

// Explicit preference applies only inside a matching $release tier. Other
// tiers remain neutral, and a preferred nonrelease region cannot beat affinity.
func rankRegionPreference(list []string, region string, affinity int) int {
	if affinity < 0 || affinity >= len(list) || list[affinity] != "$release" {
		return 0
	}
	for i, item := range list {
		if item != "$release" && (item == "*" || regionKey(item) == region) {
			return i
		}
	}
	return len(list)
}
func supportedMediaFormat(role, format string) bool {
	if role == "manual" {
		return format == "pdf" || format == "md" || format == "txt"
	}
	if role == "video" {
		return position([]string{"mp4", "mkv", "avi", "wmv", "mov", "webm", "m4v"}, format) >= 0
	}
	return format == "png" || format == "jpg" || format == "webp"
}
