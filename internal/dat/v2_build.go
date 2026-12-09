package dat

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/contentidentity"
	"rommeta/internal/releasepolicy"
)

// Group on the product, retaining every original authority name and dump.
// In particular, the opening and play discs can have different role labels.
func bundleV2Games(games []datGame) []gameBundle {
	bundles := bundleGamesBy(games, func(name string) (string, contentidentity.Profile) {
		if part, ok := parseV2Disc(name); ok && part.title != "" {
			name = part.title
		}
		return contentidentity.Analyze(name)
	})
	// Redump can distinguish names that differ only by letter case. Reserve
	// portable folders in the same sorted order on all filesystems.
	used := map[string]bool{}
	for i, b := range bundles {
		folder := b.Folder
		for n := 2; used[strings.ToLower(folder)]; n++ {
			folder = fmt.Sprintf("%s [%d]", b.Folder, n)
		}
		used[strings.ToLower(folder)] = true
		bundles[i].Folder = folder
	}
	return bundles
}

// Build directly from parsed DAT rows. Rendering a legacy card first would
// conflate the logical release and its individual technical members.
func buildV2(plan Plan, bundles []gameBundle, options ImportOptions) ([]*catalogmodel.Card, DiscSetReport, error) {
	var report DiscSetReport
	if err := ValidateImportPlan(plan); err != nil {
		return nil, report, err
	}
	if plan.DiskCount != 0 || plan.ArcadeSnapshot != "" {
		return nil, report, fmt.Errorf("v2 DAT import requires a specialist adapter for machine or disk dependencies")
	}
	cards := make([]*catalogmodel.Card, 0, len(bundles))
	priority := options.PlatformRegionPriority[plan.PlatformName]
	if len(priority) == 0 {
		priority = options.RegionPriority
	}
	for _, bundle := range bundles {
		card := &catalogmodel.Card{Version: 2, Folder: bundle.Folder, Game: catalogmodel.Game{
			SchemaVersion: 2, Title: bundle.Title, Editions: map[string]*catalogmodel.Edition{}, Discs: map[string]*catalogmodel.Entry{},
		}}
		ed := &catalogmodel.Edition{Releases: map[string]*catalogmodel.Release{}}
		var parts []v2DiscPart
		for _, g := range bundle.Releases {
			if g.IsMachine || len(g.Disks) > 0 {
				return nil, report, fmt.Errorf("unsupported v2 machine or disk dependency %q", g.Name)
			}
			if g.Name == "" || ed.Releases[g.Name] != nil || card.Game.Discs[g.Name] != nil {
				return nil, report, fmt.Errorf("missing or duplicate DAT name %q in %q", g.Name, bundle.Folder)
			}
			r := v2Release(g.Name)
			r.Authority = v2Fields(map[string]string{
				"source": authorityKey(plan), "entry_name": g.Name, "entry_id": g.ID,
				"cloneof_id": g.CloneOf, "serial": g.Serial, "version": g.Version,
			})
			target := catalogmodel.Target{Edition: "base", Release: g.Name}
			if part, ok := parseV2Disc(g.Name); ok {
				part.version = g.Version
				parts = append(parts, part)
				d := &catalogmodel.Entry{Title: r.Title, Authority: r.Authority, Extra: r.Extra}
				if len(r.Regions) > 0 {
					d.Extra["regions"] = *catalogyaml.StringSequence(r.Regions)
				}
				if len(r.Languages) > 0 {
					d.Extra["languages"] = *catalogyaml.StringSequence(r.Languages)
				}
				card.Game.Discs[g.Name] = d
				target = catalogmodel.Target{Disc: g.Name}
			} else {
				ed.Releases[g.Name] = r
				report.Skipped++
			}
			if err := appendV2Files(card, target, plan, g); err != nil {
				return nil, report, fmt.Errorf("DAT entry %q: %w", g.Name, err)
			}
		}
		if err := assembleV2Discs(card, ed, parts, plan, &report); err != nil {
			return nil, report, err
		}
		if len(ed.Releases) > 0 {
			card.Game.Editions["base"] = ed
			card.Game.DefaultEdition = "base"
			ed.DefaultRelease = releasepolicy.Choose(slices.Sorted(maps.Keys(ed.Releases)), priority, options.RegionGroups)
		}
		cards = append(cards, card)
	}
	return cards, report, nil
}

func v2Release(name string) *catalogmodel.Release {
	r := &catalogmodel.Release{Title: baseTitle(name), Regions: releaseRegions(name), Languages: releaseLanguages(name), Extra: catalogmodel.Extras{}}
	if tags := releaseTags(name); len(tags) > 0 {
		r.Extra["tags"] = *catalogyaml.StringSequence(tags)
	}
	return r
}

// Keep numbers in identifiers, serials and checksums as exact strings.
func v2Fields(fields map[string]string) catalogmodel.Extras {
	out := catalogmodel.Extras{}
	for k, v := range fields {
		if v != "" {
			out[k] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
		}
	}
	return out
}

func appendV2Files(card *catalogmodel.Card, target catalogmodel.Target, plan Plan, g datGame) error {
	roms, err := gameROMs(g)
	if err != nil {
		return err
	}
	if len(roms) == 0 {
		return nil
	}
	datFile := firstNonEmpty(plan.MemberPath, plan.InputPath)
	if datFile != "" {
		datFile = filepath.Base(datFile)
	}
	source := v2Fields(map[string]string{
		"kind": "dat", "name": authorityDisplayName(plan), "system": plan.PlatformName,
		"dat_file": datFile, "entry_name": g.Name, "entry_id": g.ID, "cloneof_id": g.CloneOf,
	})
	card.Fingerprints.SchemaVersion = 2
	for _, rom := range roms {
		// Refresh can merge per-file extensions. Never share mutable child
		// nodes with another component of the same DAT entry.
		var origin yaml.Node
		if err := origin.Encode(source); err != nil {
			return err
		}
		file := v2Fields(map[string]string{"name": rom.Name, "crc32": rom.CRC32, "md5": rom.MD5, "sha1": rom.SHA1, "sha256": rom.SHA256})
		if rom.Size != "" {
			size, err := strconv.ParseInt(rom.Size, 10, 64)
			if err != nil || size < 0 {
				return fmt.Errorf("invalid DAT file size %q", rom.Size)
			}
			file["size"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(size, 10)}
		}
		dump := v2Fields(map[string]string{"status": rom.Status, "format": strings.TrimPrefix(filepath.Ext(rom.Name), "."), "layout": plan.LayoutHint, "serial": rom.Serial})
		var f, d yaml.Node
		if err := f.Encode(file); err != nil {
			return err
		}
		extra := catalogmodel.Extras{"source": origin, "file": f}
		if len(dump) > 0 {
			if err := d.Encode(dump); err != nil {
				return err
			}
			extra["dump"] = d
		}
		card.Fingerprints.Items = append(card.Fingerprints.Items, catalogmodel.Fingerprint{Edition: target.Edition, Release: target.Release, Disc: target.Disc, Extra: extra})
	}
	return nil
}
