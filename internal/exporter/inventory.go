package exporter

import (
	"gopkg.in/yaml.v3"
	"io/fs"
	"os"
	"path/filepath"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/medianames"
	"sort"
	"strconv"
	"strings"
)

type CatalogAsset struct {
	Style         string `json:"style,omitempty"`
	StyleEvidence string `json:"style_evidence,omitempty"`
	SourceType    string `json:"source_type,omitempty"`
	Path          string `json:"path"`
	Game          string `json:"game"`
	Kind          string `json:"kind"`
	Source        string `json:"source"`
	Region        string `json:"region,omitempty"`
	Language      string `json:"language,omitempty"`
	Variant       string `json:"variant,omitempty"`
	Size          int64  `json:"size"`
}

// InventoryAvailableMedia describes local availability only. It never treats an
// unsupported role as an upload, touches a server filesystem or starts a fetch.
func InventoryMedia(root string, records []Record) ([]CatalogAsset, error) {
	seen := map[string]bool{}
	pinned := map[string]map[string]bool{}
	for _, record := range records {
		for _, media := range record.Media {
			if media.Selection == "override" {
				if pinned[record.Game] == nil {
					pinned[record.Game] = map[string]bool{}
				}
				pinned[record.Game][media.SourcePath] = true
			}
		}
	}
	assets := []CatalogAsset{}
	for _, record := range records {
		game := record.Game
		if game == "" {
			continue
		}
		if seen[game] {
			continue
		}
		seen[game] = true
		var doc struct {
			Releases map[string]any `yaml:"releases"`
		}
		gameRoot := filepath.Join(root, filepath.FromSlash(game))
		content, e := catalogfs.ReadFile(filepath.Join(gameRoot, "game.yaml"))
		if e == nil {
			e = yaml.Unmarshal(content, &doc)
		}
		if e != nil {
			return nil, e
		}
		tree, e := catalogyaml.Parse(content)
		if e != nil {
			return nil, e
		}
		exact := map[string]map[string]bool{}
		if catalogyaml.Value(tree.Root(), "addon_for") != nil {
			continue
		}
		if field(tree.Root(), "schema_version") == "2" {
			c, err := cm.Decode(filepath.Base(gameRoot), content, nil)
			if err != nil {
				return nil, err
			}
			doc.Releases = map[string]any{}
			for _, selected := range records {
				if selected.Game == game {
					addSelectedMedia(exact, c, selected)
					for k := range c.Game.MediaOwners(selected.Edition, selected.Variant) {
						doc.Releases[k] = true
					}
				}
			}
		}
		activeGamelistMedia, e := catalogyaml.GamelistMediaReferences(tree.Root())
		if e != nil {
			return nil, e
		}
		styles, e := savedMediaStyles(gameRoot)
		if e != nil {
			return nil, e
		}
		mediaRoot := filepath.Join(gameRoot, "media")
		e = catalogfs.WalkDir(mediaRoot, func(name string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if os.IsNotExist(walkErr) {
					return nil
				}
				return walkErr
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				if name != mediaRoot {
					rel, e := filepath.Rel(mediaRoot, name)
					if e != nil {
						return e
					}
					if _, ok := doc.Releases[rel]; !ok && exact[rel] == nil {
						return fs.SkipDir
					}
				}
				return nil
			}
			if parent := filepath.Dir(name); len(exact) > 0 && parent != mediaRoot {
				owner := filepath.Base(parent)
				if _, ok := doc.Releases[owner]; !ok && !exact[owner][d.Name()] {
					return nil
				}
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			rel, e := filepath.Rel(root, name)
			if e != nil {
				return e
			}
			variant, parts := medianames.SplitVariant(strings.Split(strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())), "."))
			kind := parts[0]
			if dash := strings.LastIndex(kind, "-"); dash >= 0 {
				if _, e := strconv.Atoi(kind[dash+1:]); e == nil {
					kind = kind[:dash]
				}
			}
			source, region, lang := "local", "", ""
			if len(parts) > 1 {
				source = parts[len(parts)-1]
			}
			if len(parts) > 2 {
				region = parts[1]
			}
			if len(parts) > 3 {
				lang = parts[2]
			}
			if active, managed := activeGamelistMedia[source]; managed || strings.HasPrefix(source, "gamelist.") {
				gameRel, e := filepath.Rel(gameRoot, name)
				if e != nil {
					return e
				}
				if !active[filepath.ToSlash(gameRel)] && !pinned[game][filepath.ToSlash(rel)] {
					return nil
				}
			}
			style := mediaStyle{}
			if kind == "box-front" {
				style = assetStyle(styles, name)
			}
			assets = append(assets, CatalogAsset{Style: style.style, StyleEvidence: style.evidence, SourceType: style.sourceType, Path: filepath.ToSlash(rel), Game: game, Kind: kind, Source: source, Region: region, Language: lang, Variant: variant, Size: info.Size()})
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].Path < assets[j].Path })

	return assets, nil
}

// An exported disc or migrated display default can supply an individual file
// without making its entire directory part of the selected card inventory.
func addSelectedMedia(exact map[string]map[string]bool, c *cm.Card, r Record) {
	if len(r.Media) == 0 || r.Variant == "" && len(c.Game.Discs) == 0 {
		return
	}
	basis := r.MetadataRelease
	var discs, donors, defaultDiscs map[string]string
	var key string
	if r.Variant != "" {
		base, err := c.Game.VariantBase(r.Variant)
		if err != nil || r.Edition != base.Edition || r.Release != "" || basis != base.Release {
			return
		}
		discs = variantDiscOwners(c, r.Variant, base)
		if ed, k, ok := variantDisplayDefault(c, r.Variant, base); ok {
			key = k
			donors = c.Game.MediaOwners(ed, "")
			defaultDiscs = c.Game.DiscMediaOwners(ed, k, "")
		}
	} else {
		if r.Release != "" {
			if basis != "" && basis != r.Release {
				return
			}
			basis = r.Release
		}
		discs = c.Game.DiscMediaOwners(r.Edition, basis, "")
	}
	for role, m := range r.Media {
		rel, ok := strings.CutPrefix(m.SourcePath, r.Game+"/media/")
		if !ok || !safeMediaRelative(rel) || strings.Count(rel, "/") != 1 || m.FromVariant != "" {
			continue
		}
		dir, file, _ := strings.Cut(rel, "/")
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(file), "."))
		if ext == "jpeg" {
			ext = "jpg"
		}
		if _, ok := roles[role]; !ok || !supportedMediaFormat(role, ext) {
			continue
		}
		if discs[dir] != "" {
			if m.FromRelease != "" && m.FromRelease != basis {
				continue
			}
			switch {
			case r.Variant != "" && basis == "" && m.Selection == "game":
			case r.Variant != "" && basis != "" && (m.Selection == "base" || m.Selection == "override"):
			case r.Variant == "" && r.Release == "" && m.Selection == "game":
			case r.Variant == "" && r.Release != "" && (m.Selection == "" || m.Selection == "override"):
			default:
				continue
			}
		} else {
			owner, known := donors[dir]
			if (!known && defaultDiscs[dir] == "") || m.Selection != "game" {
				continue
			}
			if owner == "" {
				owner = key
			}
			if m.FromRelease != owner {
				continue
			}
		}
		if exact[dir] == nil {
			exact[dir] = map[string]bool{}
		}
		exact[dir][file] = true
	}
}
