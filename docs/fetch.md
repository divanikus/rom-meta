# Automatic fetch source selection

For a [schema 2 catalog](catalog-v2.md#use-native-cards-in-a-trial-catalog),
select a platform with `--platform`. Add `--edition` to restrict the job
to one edition key across that platform. Check the preview and keep the
working catalog on its existing schema.

Set up accounts, keys and secret/env mappings with [source setup](source-setup.md).

For a guided selected-platform workflow, use **Fetch metadata**
in `serve --edit`. The [browser workflow](catalog-editing.md#enrich-a-platform)
shares these provider routines and keeps progress available after browser closure.
CLI fetch remains available independently, including its advanced options.

Operations shows numeric counts beside each stage: games, packages, files or bytes.
Media discovery and downloads run together. While discovery is still running,
the number of files found is provisional and the download bar is indeterminate.
Labels report available counts without promising a future total;
the catalog scan keeps its own game count. Once discovery finishes, downloads
show the final processed/total file count. Processed includes failed attempts;
downloaded, already present, failed and pending remain separate. Later extraction
and materialization stages use their own totals, not the earlier download count.

A failed, incomplete or skipped source stage offers **Retry this stage**. This
queues only that platform/source/type, even while the original operation continues.
A normal pass reuses saved matches and media; it does not force overwrite or replay
the entire batch. Quota, configuration and provider failures can still require
attention. Import and export failures return to a new reviewed plan before writes.

Omit `--source` to use `fetch.metadata`, `fetch.artwork` and `fetch.video` from
`config/sources.yaml`, in that order. `--type` selects lists. Unlisted sources are
not added; legacy `enabled` does not control selection.

```powershell
& $RomMeta fetch --data-root $DataRoot --platform scummvm
& $RomMeta fetch --data-root $DataRoot --platform scummvm --apply
```

Platform support is checked automatically when each task starts, using IGDB and
ScreenScraper platform lists, LaunchBox/OpenVGDB snapshots, or EmuMovies
directories. Opening the web wizard and reviewing tasks does not contact providers.
A missing built-in entry no longer disables a source. Existing metadata artwork
uses its saved media URLs rather than requiring a new platform mapping.

Matching accepts a unique normalized name or alias, including the DAT convention
`Manufacturer - System`. Case, spacing and punctuation differences such as
`Super Acan` / `Super A'Can` are accepted; hardware suffixes remain significant.
Explicit source names/IDs in `config/platforms.yaml` take precedence. Ambiguous
or absent identities skip the task with a mapping hint, without game searches
or new `not_found` records. Network/authentication errors remain failures that
can be retried; they do not mean the platform is unsupported.

API platform lists use the existing provider caches (seven days). IGDB reads all
pages, rather than treating the first page as the complete list. Snapshot sources
use the downloaded database itself and its derived index. No discovered mappings
are written into your configuration.

Hasheous instead checks pending cards for valid whole-ROM hashes or MAME set
identity plus matching component SHA1. Without evidence, cards are skipped without
consuming `--limit`, even with `--force-overwrite`; queryable cards still proceed.
This local scan may update the disposable catalog cache.

Without `--platform`, selection runs per actual platform directory in source
order. Exact directories precede unique aliases; unknown/ambiguous filters fail.
Empty/all-skipped runs succeed with an explanation. `--limit` is per source/type/
platform task where supported. Credentials, rate limits and quotas still apply;
missing credentials are errors.

Applied searches with no accepted match save `not_found`; automatic skips preserve
existing results. Explicit `--source` selects only those connectors; metadata
fetches still verify provider identity before looking for games. API metadata
dry runs report planned work without calling the provider; support is verified
when the task is applied.

## Reversible fetch

History is off by default. To record catalog changes, select one exact directory
name under `platforms/`. Use the same `--history` option for preview and apply.

```powershell
& $RomMeta fetch --data-root $DataRoot --platform gamegear --type metadata --source launchbox --history
& $RomMeta fetch --data-root $DataRoot --platform gamegear --type metadata --source launchbox --history --apply
```

The preview lists tasks and estimates the initial staging space from the files
already on disk. It makes no provider requests, including snapshot downloads.
The estimate covers the largest initial stage among the planned tasks.
Each task stages platform documents. Media tasks also stage the selected
provider's matching media packs or loose files across the platform.
Allow additional space for downloads, caches and retained recovery data.

Each successful source/type task that changes metadata, artwork or video
produces its own [local history entry](catalog-backups.md#local-history).
Review the transaction ID and storage figures after apply. If the provider
fails or returns a partial result, that task's staged catalog changes are
discarded. Earlier completed tasks remain committed. A retry can download the
same files again. If a warning says the platform was already published, inspect
history before retrying. Undo affects the recorded catalog files only. Provider
quotas, snapshots, package caches, source policy settings and transfer reports
remain outside the transaction.

In the browser, check **Record catalog changes in history** and choose
**Review tasks**. The plan shows the staging estimate. **Retry this stage**
keeps the recording choice. API clients can send `"history": true` to
`POST /api/catalog/enrichment-plan` for one platform. The plan exposes
`enrichment.stage_bytes` and completed tasks report `history.published`,
the transaction `id` when published, and `cost`.

Multi-platform fetch, external download plans (`--plan`) and IGDB maintenance
(`--refresh-links`, `--link-review`, `--refresh-relations`) cannot be combined
with recording. Run separate recorded passes for multiple platforms. A blocked
history write never silently switches to ordinary fetch.

## Add a reviewed mapping

Add verified provider names/IDs in `<data-root>/config/platforms.yaml`:

```yaml
"My Catalog Platform":
  aliases: [my-system]
  sources:
    launchbox: "Actual LaunchBox Platform"
    screenscraper: { id: 999, name: "Actual ScreenScraper System" }
```

Replace illustrative values with actual source identities. Overrides merge into
the embedded registry; the source must still appear in `fetch.<type>`.

ScummVM has aliases for LaunchBox, ScreenScraper (123) and EmuMovies. Other
sources are checked against their current platform lists; list-created cards
normally lack Hasheous evidence. See the [ScummVM workflow](scummvm.md) and
`rom-meta fetch --help`.

## External download plans

Select a single artwork or video job for each output file. For example,
to plan artwork from the IGDB URLs already on a native platform, run

```shell
rom-meta fetch --data-root ./trial --platform "Example Platform" --edition plus --source igdb --type artwork --plan ./art.jsonl
```

Omit `--edition` to include all playable editions. The default is JSONL.
Use a `.aria2` filename or `--plan-format aria2` for aria2. Without `--apply`,
the command writes the plan and skips downloads. EmuMovies still needs a
directory listing. Package plans use the existing EmuMovies cache paths.

Run the downloader from the data root. Artwork and video targets are
relative to that root, with forward slashes. For native cards, JSONL rows
include the actual `game` folder and `edition` key. Both formats use
`media/<edition>/` for shared art within an edition and `media/<release>/`
for release-specific files. Ambiguous owners stop publication. An external
downloader writes ordinary files and cannot insert members into a ZIP. Use built-in
fetch with `--apply` for direct packed writes.

## IGDB relationships

Use `--source igdb --type metadata --refresh-relations` with one platform.
Preview identifies the scopes that need a relationship lookup.
Add `--apply` to refresh relationships and game types where the matches
are stored. Existing relationship lists, including empty ones, are skipped
unless `--force-overwrite` is set. On native cards, `--edition` selects
that edition, its releases and game-level matches targeting only that
edition. Omit the filter to include shared game observations. A provider
relationship never moves a release or changes catalog membership.

## Reviewed identity-only IGDB links

For known foreign IDs that need official platform/slug confirmation or a reviewed
replacement/suppression, use [the scoped link workflow](igdb-links.md),
`fetch --refresh-links --link-review <JSON>`. It does not rescrape full metadata
or media and does not use global `--force-overwrite`.

## EmuMovies video directories

Video requires an exact normalized platform name or explicit alias before choosing
HD, HQ, then SQ. Shared affixes do not establish identity: Xbox 360 cannot supply
Xbox, nor Game Boy Color supply Game Boy. Missing directories skip; failed FTP
listings error. PS3 Retail is an explicit alias; PSN/hacks are not implicit fallbacks.

Mappings use the registry and `config/platforms.yaml`. Quality preference does
not guarantee coverage. Changing a mapping does not validate/replace earlier
files; review saved paths and make a backed-up scoped replacement when needed.

Name matching retains edition, hardware and unknown qualifiers, stripping only
recognized region/language, revision/version and disc attributes from the base.
Generic aliases cannot erase qualifiers or cross editions. Known source regions
need compatible releases; regional preference cannot retarget an edition.
Ambiguous/incompatible candidates skip.

On PSP, a catalog-side No-Intro `(Minis)` collection label can match an untagged
media name. This applies to video and artwork, records `psp_minis_label` in match
evidence and keeps the original release key. Explicit source labels, regions,
other qualifiers and ambiguous owners remain significant; labels are not removed
globally. Provider coverage can still be incomplete.

Partial fetch appends matches only for successful new downloads, preserving prior
matches, custom fields and recovery evidence. Failed/zero downloads add no match;
existing files resume by presence. These rules do not retroactively verify old media.

## Progress, partial results and resume

Catalog discovery and file transfers have separate counters. Applied media fetch
shows downloaded, existing, failed and pending files, transferred bytes, average
rate and elapsed time. Pending counts discovered work; the final catalog size is
not a download percentage. Logs receive throttled totals and a final update.

Individual download or metadata lookup errors produce an `incomplete` result and
a nonzero exit status. Independent source jobs continue; the final summary counts
completed, incomplete, failed and skipped jobs. A normal `not found` is not an error.
Successful files and source matches remain saved. EmuMovies extracts complete
packages even when another package failed; incomplete multipart archives wait.

To resume, **run the same command with `--apply` again**. Existing files are
skipped; failed and unstarted downloads are attempted. This uses the normal
catalog/provider discovery pass. No retry-specific flag is needed, and existing
files are not revalidated or overwritten. Provider quotas may require waiting.

Applied media fetch writes a separate JSONL outcome report per pass under
`.rommeta/runs/`, with catalog-relative targets and credential-free source URLs.
HTTP artwork records existing, duplicate, limit-skipped, downloaded and failed
candidates; EmuMovies records existing and attempted video/archive files, including
individual archive parts. Reports retain all recorded failures even when console
details are shortened. A later pass keeps earlier reports. Reports describe
processed candidates, not unseen work after a quota stop or forced termination.

## Primary spellings and saved negative results

LaunchBox tries primary names, then a unique region-labelled provider name for
the release's known region, then a compatible primary word-boundary variant such
as BattleCity/Battle City. Unscoped alternate names are descriptive. Collisions,
incompatible editions and known disjoint regions remain unmatched. Bounded hash
lookup and new defaults prefer official releases, retaining all-unofficial order.

Metadata and EmuMovies name comparisons retain attached/suffix `+` and terminal
primes (`Zero 2'`). Closing subtitle quotes and spaced component separators remain
formatting. A folded card's generic title/aliases cannot erase release edition
markers in LaunchBox. Explicit verified regional/branding aliases remain useful
when a provider uses a different name.

OpenVGDB checks contradictory external identities conservatively: ignore transport
numbers, compare the same series/known region, and respect explicit same-card
regional/reissue associations. A coherent sibling release can expose a borrowed
predecessor reference. Opaque or unconfirmed differences do not prove a conflict;
arbitrary wrong prose/artwork still needs independent evidence.

EmuMovies can omit `(NDSi Enhanced)` on DS media only when the remaining title
identity matches exactly, including edition markers. Existing media presence
still controls resume; matcher improvements do not relocate old files automatically.

Saved `not_found` results are skipped on normal resume. After a matcher/snapshot
fix, deliberately refresh the affected provider:

```shell
rom-meta fetch --data-root "/path/to/catalog" --platform nes --source launchbox --type metadata --force-overwrite
rom-meta fetch --data-root "/path/to/catalog" --platform nes --source launchbox --type metadata --force-overwrite --apply
```

Review before apply. This replaces selected-provider results, including negatives;
other providers and explicit overrides remain. Headered/headerless hashes still
represent different bytes.

LaunchBox matching includes explicit catalog `aliases` within the selected
platform. Conflicting aliases and unofficial-release guards still apply.
ScreenScraper responses naming a different system are rejected even if its API
returns them for the requested system. A declared child system remains eligible.

WiiWare video matching can omit the catalog's `(WiiWare)` label only inside the
provider's exact Nintendo WiiWare directory. Wii disc videos cannot use this
fallback; regions, edition qualifiers and ambiguous owners remain checked.

Digital DATs keep their own catalog platforms: `wiidigital` selects Wii Digital
CDN, `wiiueshop` selects Wii U Digital CDN, and `ps3psn` selects PS3 PSN Content.
The `wii`, `wiiu` and `ps3` aliases select disc catalogs. Provider metadata uses
the corresponding hardware platform; EmuMovies uses WiiWare, Wii U eShop or PSN.
IGDB uses the exact provider names `Wii` and `Wii U`; local source overrides
should use those names too.
Explicit catalog/CLI aliases take precedence over shared provider platform names.

Hasheous defaults to one request per second, shared by its workers. On HTTP 429
it honors `Retry-After`, Hasheous `retryAfterSeconds` and legacy `retry_after`,
keeps a slower request pace after recovery, and stops resumably if retries fail.
Existing local `sources.hasheous.api.rate_limit_per_second` overrides remain in
force. Server profile limits can differ; see [Hasheous rate limiting](https://github.com/gaseous-project/hasheous/wiki/Rate-Limiting).

ScreenScraper's daily quota and its HTTP 431 return-tomorrow response stop that
provider's run. Incomplete searches remain resumable instead of becoming saved
negative matches. Other HTTP 431 errors retain their normal error handling.

LaunchBox's explicit `ReleaseType: Homebrew` or `Unlicensed` also supplies
unofficial classification when its title has no tag. The value is retained in
source metadata and the snapshot cache. A plain released/unreleased record does
not establish an unofficial match; edition and ambiguity checks still apply.

Grouped media for an edition with a different plus/prime marker stays in that
edition’s release folders. Identical URLs retain each required release path.
Existing files need a reviewed ownership repair; fetch does not relocate them.

Export media fallback also retains plus/prime boundaries. A known metadata
release selects its own folder even for an unverified catalog-name association;
this does not verify the ROM dump. Reviewed media overrides remain explicit.

If a source explicitly gives the same media URL to different editions, it remains
shared; that URL alone cannot establish exclusive edition ownership.
