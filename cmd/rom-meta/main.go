package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"rommeta/internal/appinfo"
	"rommeta/internal/catalog"
	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogchanges"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/exporter"
)

func main() { os.Exit(runCommand()) }

func runCommand() (code int) {
	var releaseWriter func()
	changes := catalogchanges.Begin(func(root, platform string) error {
		fmt.Fprintf(os.Stderr, "Updating catalog index: %s\n", platform)
		return exporter.RefreshPlatformIndex(root, platform)
	})
	defer catalogfs.Cleanup()
	defer func() {
		defer func() {
			if releaseWriter != nil {
				releaseWriter()
			}
		}()
		if err := changes.Finish(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			if code == 0 {
				code = 2
			}
		}
	}()
	args := os.Args[1:]
	if len(args) > 1 && args[0] == "help" {
		args = append(append([]string{}, args[1:]...), "--help")
	}
	if len(args) == 0 || isHelpArg(args[0]) {
		printUsage()
		return
	}

	writeRoot, writing := catalogWriterRoot(args)
	if writing {
		if err := catalogaccess.Check(writeRoot); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	if root, needed := catalogReaderRoot(args); needed && !writing {
		release, err := catalogaccess.Read(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		defer release()
	}
	if writing {
		var err error
		releaseWriter, err = catalogedit.Lock(writeRoot)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	switch args[0] {
	case "version", "--version":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "version accepts no arguments")
			return 2
		}
		fmt.Println(appinfo.DisplayName())
	case "catalog":
		if err := runCatalog(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "gamelist":
		if err := runGamelist(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	case "scummvm":
		if err := runScummVM(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "dat":
		if err := runDAT(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "romm":
		if err := runRomM(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "launchbox":
		if err := runLaunchBox(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	case "export":
		if err := runExport(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "fetch":
		if err := runFetch(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "init":
		if err := runInit(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "platforms":
		if err := runPlatforms(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "sources":
		if err := runSources(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "serve":
		if err := runServe(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
	case "validate":
		if len(args) > 1 && isHelpArg(args[1]) {
			printValidateUsage()
			return
		}
		if len(args) > 2 || len(args) > 1 && strings.HasPrefix(args[1], "-") {
			fmt.Fprintln(os.Stderr, "usage: rom-meta validate [root]")
			return 2
		}
		root := "."
		if len(args) > 1 {
			root = args[1]
		}
		progress := newTerminalProgress(os.Stdout)
		issues, err := catalog.ValidateWithOptions(root, catalog.ValidateOptions{
			Progress: func(snapshot catalog.ValidateProgress) {
				progress.UpdateTask("validate", validateProgressStage(snapshot), snapshot.Current, snapshot.Total, validateProgressLabel(snapshot))
			},
		})
		progress.Done()
		if err != nil {
			fmt.Fprintf(os.Stderr, "validation failed: %v\n", err)
			return 2
		}
		if len(issues) > 0 {
			for _, issue := range issues {
				fmt.Fprintf(os.Stderr, "%s: %s\n", issue.Path, issue.Message)
			}
			return 1
		}
		fmt.Println("Validation passed. Catalog looks consistent.")
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", args[0])
		printUsage()
		catalogfs.Cleanup()
		return 2
	}
	return
}

func isHelpArg(value string) bool {
	return value == "help" || value == "-h" || value == "--help"
}

func formatCount(value int) string {
	text := strconv.Itoa(value)
	if value < 0 {
		text = strings.TrimPrefix(text, "-")
	}
	if len(text) <= 3 {
		if value < 0 {
			return "-" + text
		}
		return text
	}
	var parts []string
	for len(text) > 3 {
		parts = append([]string{text[len(text)-3:]}, parts...)
		text = text[:len(text)-3]
	}
	parts = append([]string{text}, parts...)
	result := strings.Join(parts, ",")
	if value < 0 {
		return "-" + result
	}
	return result
}

func printUsage() {
	fmt.Println(`RomMeta builds and reads portable ROM metadata catalogs.

Usage:
  rom-meta <command> [options]
  rom-meta <command> --help
  rom-meta --version

First catalog:
  rom-meta init <catalog>
  rom-meta dat plan <platform.dat-or-zip>
  rom-meta dat import <platform.dat-or-zip> --data-root <catalog>
  rom-meta dat import <platform.dat-or-zip> --data-root <catalog> --apply [--history]
  rom-meta serve --data-root <catalog>

Commands:
  init       Initialize catalog folders and source configuration.
  dat        Plan and import DAT/XML releases and fingerprints.
  scummvm    Import game cards from official ScummVM data.
  gamelist   Import private ES-DE metadata and referenced media.
  fetch      Collect configured metadata, artwork and video.
  sources    Inspect configuration, credentials readiness and coverage.
  platforms  List codes, aliases, catalog availability and export support.
  validate   Check catalog layout and metadata; usage: validate [root].
  catalog    Inspect status, prune placeholders, label media, fold or split cards.
  serve      Start one catalog browser, API and OpenAPI/Swagger service.
  export     Add/enrich ES-DE or LaunchBox entries; optionally generate a package.
  launchbox  Compatibility alias for LaunchBox package installation.
  romm       JSON protocol helpers for the RomM server importer example.
  version    Print the build version.

Catalog mutations default to preview; --apply writes changes.
init creates a data root. HTTP metadata is read-only; lookup may maintain optional indexes.
Run catalog preparation and consumer imports sequentially.
Main workflow: dat import -> fetch -> catalog fold -> export.
Detailed flags: rom-meta <command> --help or rom-meta help <command>.`)
}

func printCatalogUsage() {
	fmt.Println(`rom-meta catalog inspects and cleans the local portable catalog.

Usage:
  rom-meta catalog edition-apply --platform <folder> [--data-root <root>] (--template | --decisions <file> [--json] [--apply --revision <token>])
  rom-meta catalog disc-apply --platform <folder> [--data-root <root>] (--template | (--decisions <file> | --reviewed <file>) [--json] [--apply --revision <token>])
  rom-meta catalog disc-review --platform <folder> [--platform <folder> ...] [--data-root <root>] [--json] [--original-root <root> --review <file> ...]
  rom-meta catalog inspect --platform <folder> [--data-root <root>] [--json] [--preview-v2 [--assemble-disc-sets] [--defer-disc-review] [--review <file>] [--profile <file>]]
  rom-meta catalog inspect --platform <folder> [--data-root <root>] --preview-v2 [--assemble-disc-sets] --review-template
  rom-meta catalog migrate --platform <folder> [--assemble-disc-sets] [--defer-disc-review] [--review <file>] [--data-root <root>] [--json] [--apply --revision <token>]
  rom-meta catalog migrate --recover <id> [--data-root <root>] [--json] [--apply --revision <token>]
  rom-meta catalog history [--data-root <root>] [--platform <name>] [--card <text>] [--json]
  rom-meta catalog history usage [--data-root <root>] [--json]
  rom-meta catalog history expire --before <date> [--apply --revision <revision>] [--data-root <root>] [--json]
  rom-meta catalog history show|diff <id> [--data-root <root>] [--json]
  rom-meta catalog history undo|redo <id> [--data-root <root>] [--apply [--revision <revision>] [--keep-backup]] [--json]
  rom-meta catalog status [--data-root <root>] [--platform <name>] [--details]
  rom-meta catalog prune-empty [--data-root <root>] [--platform <name>] [--details] [--apply]
  rom-meta catalog media-names [--data-root <root>] [--platform <name>] [--source launchbox] [--match <text>] [--details] [--apply]
  rom-meta catalog split --data-root <root> --review-plan <json> [--details] [--apply] [--keep-backup] [--history]
  rom-meta catalog fold [--data-root <root>] [--platform <name>] [--match <text>] [--editions-only] [--review-plan <json>] [--details] [--apply|--interactive] [--keep-backup] [--history]

Commands:
  status       Report platform, game, release, metadata coverage, media, and empty-game counts.
  prune-empty  Delete empty games only when --apply is passed.
  media-names  Label existing artwork variants offline using saved source categories.
  inspect      Check v1 and v2 cards and their companion references without writes.
  edition-apply  Preview or journal same-card edition splits.
  disc-apply   Preview or journal confirmed native disc decisions.
  disc-review  Prepare read-only proposals for deferred v2 discs.
  migrate      Preview or journal a v1 to v2 platform migration, or recover an interruption.
  history      Inspect, preview and reverse recorded catalog transactions.
  backups      List retained backups; --delete <name> --apply removes one.
  fold         Preview or merge game folders using source IDs or accepted MAME relationships.

Options:
  --assemble-disc-sets  Include eligible local disc sets in v2 inspection or migration.
  --defer-disc-review   Preserve unresolved discs for later review in v2.
  --review-template     Draft disc sets, alternative pressings and standalone releases in YAML.
  --history           Opt in to history for fold or split. Migration always records history.
  --keep-backup       Retain originals after fold, split, undo or redo. Off by default.
  --data-root <root>  Data root containing platforms/.
  --platform <name>   Limit to one platform. Inspect and migrate require the exact folder.
  --details           Include detailed status, cleanup, or fold candidates.
  --apply             Confirm a write. Without it, mutating commands are dry runs.
  --interactive       Review fold candidates one by one. yes applies; no saves a rejection marker.`)
}

func printCatalogStatusUsage() {
	fmt.Println(`rom-meta catalog status reports the current local catalog shape.

Usage:
  rom-meta catalog status [--data-root <root>] [--platform <name>] [--details]

Options:
  --data-root <root>  Data root containing platforms/.
  --platform <name>   Limit to one platform. Short aliases such as n64 or segacd are accepted.
  --details           Include empty-game details.`)
}

func printCatalogPruneEmptyUsage() {
	fmt.Println(`rom-meta catalog prune-empty removes empty games with no metadata or media.

Usage:
  rom-meta catalog prune-empty [--data-root <root>] [--platform <name>] [--details] [--apply]

Options:
  --data-root <root>  Data root containing platforms/.
  --platform <name>   Limit to one platform. Short aliases such as n64 or segacd are accepted.
  --details           Include candidate folders.
  --apply             Delete candidates. Without this flag, the command is a dry run.`)
}

func printCatalogFoldUsage() {
	fmt.Println(`rom-meta catalog fold merges compatible game bundles while preserving metadata.

Usage:
  rom-meta catalog split --data-root <root> --review-plan <json> [--details] [--apply] [--keep-backup] [--history]
  rom-meta catalog fold [--data-root <root>] [--platform <name>] [--match <text>] [--editions-only] [--review-plan <json>] [--details] [--apply|--interactive] [--keep-backup] [--history]

Options:
  --data-root <root>  Data root containing platforms/.
  --platform <name>   Limit to one platform. Short aliases such as n64 or segacd are accepted.
  --match <text>      Only show or apply candidate groups whose titles/evidence contain this text.
  --review-plan       Use reviewed partitions and SHA256 checks; exclusive of filters/interactive.
  --editions-only     Inspect explicit edition/port families; different content stays separate.
  --details           Include fold candidates, target names and identity evidence.
  --apply             Merge eligible candidates; held groups remain unchanged. Default: dry run.
  --interactive       Ask "Apply fold? yes/no/skip/quit" for each candidate.
  --keep-backup       Retain originals under backups/ after success; off by default.
  --history           Estimate on dry run. Record decisions under .rommeta/history/ on apply.
                      Saves prior metadata, notes and media locally. Unsupported files, unsafe
                      archives or suspected secrets block the write. MAME folds include set bindings.
                      Off by default. Use catalog history to inspect and preview undo.

Regional titles and existing files:
  Saved provider aliases can link regional titles on the same platform.
  Regional merges require compatible content and pairwise identity confirmation.
  Different titles need two independent providers or an anchored, region-matched alias.
  Demos, supplements, different editions and mixed legacy cards remain separate.
  --details explains held groups and media collisions; no provider requests are made.
  PS3 disc serials use a bundled, reviewed identity registry; unknown or mixed cards stay separate.
  Xbox 360 Redump serials discover additional candidates, never automatic identities.
  Serial-only links need --interactive confirmation; conflicts remain held.
  Existing keep-separate markers and provider matching safeguards remain in effect.
  Identical colliding files are deduplicated; distinct media variants are retained.
  --keep-backup retains original platforms; off by default. Stop writers before --apply.

MAME:
  Accepted MAME sets use the same grouping rules as DAT import, preserving set bindings.
  New imports already fold by default; running fold again normally has nothing to change.
  Preview with --platform Arcade --details; add --apply to merge or rename existing cards.
  Metadata and media are preserved. Original backups require --keep-backup.
  One snapshot is supported, including partial imports; splits and conflicting data are held.
  Source-ID interactive/review-plan modes do not change MAME bindings; --editions-only excludes them.

Config:
  config/catalog.yaml controls the region priority used to choose the kept folder.
  fold.region_priority is the global default, and fold.platforms.<platform>.region_priority can override it.
  fold.region_groups maps region aliases such as USA, US, JAP, JA, China, CN, ZH, Germany, France, or Russia into priority groups.
  game.yaml can disable reviewed bad source identities with fold.ignore_evidence: ["source.field=value"].`)
}

func printValidateUsage() {
	fmt.Println(`rom-meta validate checks catalog layout and minimal metadata contracts.

Usage:
  rom-meta validate [root]

Arguments:
  root  Data root to validate. Defaults to the current directory.`)
}
