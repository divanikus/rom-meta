package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

type inspectedCard struct {
	Deferred        bool              `json:"deferred_disc_review,omitempty"`
	AddonFor        string            `json:"addon_for,omitempty"`
	AddonUnresolved bool              `json:"addon_unresolved,omitempty"`
	Addons          []string          `json:"addons,omitempty"`
	Preview         *migrationPreview `json:"preview_v2,omitempty"`
	Folder          string            `json:"folder"`
	Version         int               `json:"schema_version"`
	Title           string            `json:"title"`
	Editions        int               `json:"editions"`
	Releases        int               `json:"releases"`
	DiscSets        int               `json:"disc_sets"`
	Discs           int               `json:"discs"`
	Variants        int               `json:"variants"`
	Fingerprints    int               `json:"fingerprints"`
	FilenameHints   int               `json:"filename_hints"`
	DefaultEdition  string            `json:"default_edition,omitempty"`
	DefaultRelease  string            `json:"default_release,omitempty"`
	Holds           []string          `json:"holds,omitempty"`
}

func runCatalogInspect(args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Println(`rom-meta catalog inspect --platform <folder> [--data-root <root>] [--json] [--preview-v2 [--assemble-disc-sets] [--defer-disc-review] [--review <file>] [--profile <file>]]
rom-meta catalog inspect --platform <folder> [--data-root <root>] --preview-v2 [--assemble-disc-sets] --review-template

Read one platform as v1 and v2 cards and check companion references.
Reports logical releases, discs, add-on links, metadata defaults and review holds.
An add-on without its exact parent folder remains readable as inventory.
Fingerprint totals include filename hints with optional size and no checksum.
--preview-v2 checks conversion in memory. Use --assemble-disc-sets to
include eligible local sets. Use --defer-disc-review to keep unresolved
discs and their review markers in v2 without guessing membership.
Explicit reviews still require confirmation. Use --review-template
separately to draft decisions. PlayStation and Saturn drafts may group discs
with different subtitles. PlayStation drafts can also pair a disc with
a separately titled second disc. Confirm only if both belong to the same
edition. Matching the set requires both discs by default. No boot disc
is selected. Mark a bundled extra with optional: true on its slot.
For a separate inventory-only add-on, replace sets with addon_for
listing the exact parent card and all local releases.
CD-i drafts may suggest standalone volumes.
Saturn and Sega CD drafts may suggest alternative pressings for existing
slots under add_alternatives. Check each proposed pressing against the
preferred disc and verify that each standalone disc runs on its own.
If multiple sets own the old default disc, add default_release to the
card's review row with one exact owning release key. This only selects
the metadata default. Save the draft outside the catalog and pass
confirmed decisions with --review. Use --preview-v2 --json to obtain
source_sha256 for both sides of a reviewed companion set. External
slots use card and source_sha256. A local unnumbered main release
requires main: true on slot 1 and a reviewed optional supplement.
--review also accepts same-card edition placements. Use --profile to preview
qualified artwork overrides. No catalog, index, history or settings are written.`)
		return nil
	}
	flags := flag.NewFlagSet("catalog inspect", flag.ContinueOnError)
	root := flags.String("data-root", ".", "catalog root")
	platform := flags.String("platform", "", "exact platform folder")
	jsonOut := flags.Bool("json", false, "print a JSON array")
	preview := flags.Bool("preview-v2", false, "check proposed v2 references in memory")
	assemble := flags.Bool("assemble-disc-sets", false, "preview assembly of eligible local disc sets")
	deferReview := flags.Bool("defer-disc-review", false, "preserve unresolved discs for later review in v2")
	template := flags.Bool("review-template", false, "print a YAML draft for disc review")
	review := flags.String("review", "", "reviewed disc sets, optional slots, alternative pressings, standalone releases, add-ons, shared disc defaults and edition placements")
	profile := flags.String("profile", "", "export profile with artwork overrides")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || !catalogedit.Component(*platform) {
		return fmt.Errorf("catalog inspect requires one exact --platform folder")
	}
	if *deferReview && (!*preview || *template) {
		return fmt.Errorf("--defer-disc-review requires --preview-v2 and cannot be combined with --review-template")
	}
	if *template && (!*preview || *jsonOut || *review != "" || *profile != "") {
		return fmt.Errorf("--review-template requires --preview-v2 and cannot be combined with --json, --review or --profile")
	}
	if *assemble && !*preview {
		return fmt.Errorf("--assemble-disc-sets requires --preview-v2")
	}
	if !*preview && (*review != "" || *profile != "") {
		return fmt.Errorf("--review and --profile require --preview-v2")
	}
	dir := filepath.Join(*root, "platforms")
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid platforms directory")
	}
	cards, err := catalogmodel.ReadPlatform(filepath.Join(dir, *platform))
	if err != nil {
		return err
	}
	if *template {
		draft, err := dat.MigrationReviewTemplate(*platform, cards, *assemble)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(draft)
		return err
	}
	var previews map[string]*migrationPreview
	if *preview {
		previews, err = previewMigration(*platform, cards, *review, *profile, *assemble, *deferReview)
		if err != nil {
			return err
		}
	}
	unresolved := catalogmodel.UnresolvedAddons(cards)
	children := map[string][]string{}
	for _, card := range cards {
		if link := card.Game.AddonFor; link != nil {
			children[link.Card] = append(children[link.Card], card.Folder)
		}
	}
	rows := make([]inspectedCard, 0, len(cards))
	for _, c := range cards {
		g := &c.Game
		row := inspectedCard{
			Deferred: c.Version == 2 && c.HasDeferredDiscs(),
			Preview:  previews[c.Folder], Folder: c.Folder, Version: c.Version, Title: g.Title,
			Editions: len(g.Editions), Discs: len(g.Discs), Variants: len(g.Variants),
			Fingerprints: len(c.Fingerprints.Items), Holds: slices.Clone(c.Holds),
		}
		if g.AddonFor != nil {
			row.Version = g.SchemaVersion
			row.AddonFor = g.AddonFor.Card
			_, row.AddonUnresolved = unresolved[c.Folder]
		}
		row.Addons = children[c.Folder]
		slices.Sort(row.Addons)
		for _, f := range c.Fingerprints.Items {
			if f.FilenameHint() {
				row.FilenameHints++
			}
		}
		for _, ed := range g.Editions {
			row.Releases += len(ed.Releases)
			for _, r := range ed.Releases {
				if r.DiscSet != nil {
					row.DiscSets++
				}
			}
		}
		if c.Version == 2 {
			row.Holds = append(row.Holds, c.DeferredDiscReasons()...)
			for _, key := range slices.Sorted(maps.Keys(g.Discs)) {
				if hold := g.Discs[key].Hold; hold != "" && !slices.Contains(row.Holds, fmt.Sprintf("entry %q: %s", key, hold)) {
					row.Holds = append(row.Holds, fmt.Sprintf("disc %q: %s", key, hold))
				}
			}
		}
		row.DefaultEdition, row.DefaultRelease, _ = c.Default()
		rows = append(rows, row)
	}
	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	fmt.Printf("Platform %s, %d cards (read-only)\n", *platform, len(rows))
	for _, row := range rows {
		fmt.Printf("%s [v%d] %d editions, %d releases, %d disc sets, %d discs, %d variants, %d fingerprints (%d filename hints)\n", row.Folder, row.Version, row.Editions, row.Releases, row.DiscSets, row.Discs, row.Variants, row.Fingerprints, row.FilenameHints)
		if row.Deferred {
			fmt.Println("  Deferred disc review")
		}
		if row.AddonFor != "" {
			fmt.Printf("  Add-on for %s (inventory only)\n", row.AddonFor)
			if row.AddonUnresolved {
				fmt.Println("  Warning: parent card unavailable on this platform")
			}
		}
		for _, child := range row.Addons {
			fmt.Printf("  Add-on %s\n", child)
		}
		if row.DefaultRelease != "" {
			fmt.Printf("  Metadata default %s / %s\n", row.DefaultEdition, row.DefaultRelease)
		}
		if row.Preview != nil {
			row.Preview.print()
		}
		for _, hold := range row.Holds {
			fmt.Printf("  Review %s\n", hold)
		}
	}
	return nil
}
