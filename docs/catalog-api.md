# Catalog browser and API

`rom-meta serve` hosts a browser, catalog API and local media on one
address. It uses the portable catalog without provider acquisition or a new
authoritative database. Consumers include the
[RomM importer](romm-server-importer.md) and
[ES-DE exporter](offline-export.md#export-from-a-remote-catalog) and
[LaunchBox exporter](launchbox-export.md). LaunchBox rendering runs on the client
after export API validation. Clients send the shared YAML profile unchanged,
including LaunchBox preferences; use a current server that accepts these fields.

### Native card compatibility

See the [schema 2 workflow](catalog-v2.md#use-native-cards-in-a-trial-catalog).
Records and manual choices can qualify a release with `edition`.
Manual targets list `editions` and `variants`. The unqualified list omits
duplicate release keys. An unverified filename can supply scoped suggestions
on a skipped lookup input. It never supplies a verified input. Provider
ownership includes observations stored on editions and releases, counted
once per card for each provider ID and claim type.

## Serve a complete catalog for native-inventory lookups

```shell
rom-meta serve --data-root /catalog
```

Catalog mode needs no ROM mount, token, profile or `--all`. Default address:
`127.0.0.1:8787`; use `--addr` to change it. `--profile` overrides priorities from
`sources.yaml`. Startup reads platform headers/profile, not the full media library.
The browser (`/`), API index (`/api`) and documentation (`/docs`, `/openapi.json`)
share this process. Catalog access is read-only by default. Add `--edit` to enable
[DAT upload/import, card corrections and fold review](catalog-editing.md).
The portable `/v1` consumer contracts remain read-only.

The ordinary browser and `GET /api/game` show explicit saved game fields over a
source overview, all saved descriptions, releases, variants and local media.
For v2 cards, the media list includes active gamelist files referenced by
the game or any of its editions. Unreferenced recovery files stay hidden.
Provider observations stay separately inspectable; collapsed catalog YAML also
retains unknown owner fields and release-specific overrides. The source-match
badges/filter still describe provider coverage, not all available metadata.

### Browser operations

The browser has Library, Operations and Settings navigation.
Operations → Add job opens import, metadata fetching and export setup.
`GET /api/operations` reconnects to this server's DAT jobs without starting work.
Editable catalog servers also provide multipart `POST /api/catalog/import-upload`
and JSON `import-plan`, `import-apply`, `import-dismiss` under `/api/catalog/`.
Plans/apply commands use the operation ID and revision; writes share the CLI
catalog lock. Closing the browser does not cancel accepted work. Records are
server-session state, expire after 24 inactive hours, and do not survive restart.
See [the import workflow and limits](catalog-editing.md#import-into-a-new-library)
and the embedded OpenAPI reference for request shapes.

### Multi-platform duplicate review

`POST /api/catalog/fold-plan` accepts either `platform` or `platforms`
(1–256 distinct catalog platforms). Explicit `games` comparisons require one
platform. A batch returns one plan ID, its `platforms`, and globally unique
group IDs; every group's `Platform` identifies its own catalog scope.
Preview and Apply use those group IDs and revisions as for single-platform plans.
All selected platforms are validated before the first write, under the shared
writer lock. Transactions remain per platform; a later failure reports earlier
completed work and recovery locations. Continuation rebuilds the remaining batch.
See [fold review](catalog-editing.md#let-fold-prepare-the-work) for lifetime,
confirmation and recovery rules.

Fold apply results include an `operation_id` for the batch and a `published`
list when work was saved. Each row names the platform and its `applied`,
`kept_separate` and optional `backups`. An ordinary platform publication adds
its own `transaction_id` and the shared `operation_id`. MAME uses a separate
binding-aware publication. A conflict after an earlier success returns the
completed scope in `result` even on HTTP 409. Rebuild the plan for remaining
work. IDs are returned even when history is off.

`POST /api/catalog/fold-apply` accepts an optional boolean `history` (default
`false`), independent of `keep_backup`. Set `history` to `true` to record
merges and keep-separate decisions on the server. Recorded Arcade folds
include the active MAME binding in the same reversal unit. Send the plan and
decisions to `POST /api/catalog/fold-history` for per-platform `estimates`
before apply. This leaves the review available. A later recording or publication failure can still leave
earlier platforms saved. Use `result.published` to identify them and inspect
[local history](catalog-backups.md#local-history) on disk to verify journal
status.

The editor accepts `history: true` for preview and save. Review
`history.cost` before saving. For ordinary DAT uploads include the same
choice in plan and apply. [Recorded fetch](fetch.md#reversible-fetch)
stores the choice in its single-platform plan and reports one result per
task. See [coverage and cost definitions](catalog-backups.md#local-history).

### Catalog history and reversal

The following routes require `serve --edit` and the server's usual access
checks. Use same-origin JSON requests for POST.

| Request | Result |
| --- | --- |
| `GET /api/catalog/history?platform=Console&card=Example` | `entries` array. Both filters are optional. |
| `GET /api/catalog/history-usage` | Counts and logical bytes for the entire journal. |
| `POST /api/catalog/history-expire` | [Preview a cutoff and confirm its revision](catalog-backups.md#history-storage-and-expiration). Affects all platforms. |
| `GET /api/catalog/history?id=<id>` | One transaction with changed paths and before/after evidence. |
| `POST /api/catalog/history-preview` with `{"id":"<id>"}` | One transaction with eligibility, action and a revision when eligible. |
| `POST /api/catalog/history-apply` | A `result` with the new transaction ID and publication status. |

Select one platform transaction. Inspect `hold` if `eligible` is false.
File evidence runs from the original before state to the after state.
Reverse that order when displaying an undo or redo preview. Submit the
preview's exact `id`, `action` and `revision` only after confirmation.

```json
{"id":"<id>","action":"undo","revision":"<preview-revision>","confirm":true,"keep_backup":false}
```

`keep_backup` is optional. For redo, preview the undo transaction ID and
submit its returned `action` and `revision`. Each apply rechecks the current
catalog under the writer lock. Check `result.published` even on HTTP 409.
If publication succeeded, inspect the new transaction before proceeding.
See [reversal rules](catalog-backups.md#inspect-and-reverse-a-transaction).

### Library settings

Editable servers expose `GET/POST /api/catalog/settings`. GET returns sections,
field values and per-file revisions without credential values. POST supplies a
section ID, its revision and only changed field IDs/values. Saves share the CLI
writer lock, preserve unrelated YAML and update catalog revision state. Settings
include priorities, acquisition, provider connections, fold regions, local platform
mappings and media policies. See [settings scope](catalog-editing.md#edit-library-settings).

### Card sections

The card has three tabs in both Library and Export preview:

- **Overview**: the cover and a vertical field list form the left column; the
  description and, in Library, all alternate names form the right column. Sources
  come next, followed by Media on the same page. Library retains gallery source
  filters and original provider observations/alternate descriptions; Export preview
  shows selected media and choice explanations, without original provider blocks.
  Long values/names wrap; narrow cards stack the cover, fields and content.
- **Releases & fingerprints**: the edition register and recorded file names,
  sizes, formats, payload kinds, CRC32, MD5, SHA-1 and SHA-256 when available.
  Expand a file to see complete selectable hashes and derivative IDs. Filter by
  exact release/variant or search filenames/hashes; Show more loads another page.
  With **Edit card**, this tab also manages editions, release membership,
  physical discs and disc sets on native cards. See [editing](catalog-editing.md#edit-releases-and-fingerprints).
- **Raw**: stored catalog YAML in Library; native XML template, media destinations
  and selected-field provenance in Export preview.

Sources and Media have labelled blocks within Overview, in that order, not extra tabs.
Provider selection and gallery filters retain keyboard focus on the same page.
Layout follows the actual card panel width. Edition selection/feedback remains in
an opened export card; selection notes are collapsed. Fingerprints are catalog
records, not a live ROM verification. They load only when requested, independently
of export policy and without writable caches or media/ROM payload reads. Malformed
fingerprints do not block Overview. Per-card results are cached for the page
session. Returning from the card editor loads missing results and refreshes them
after saved edits; reselect/reload to refresh external edits.

`GET /api/fingerprints?platform=<folder>&game=<folder>` returns `fingerprints`,
`total` (filtered), `registered_total`, `offset` and `limit`. Default pages contain
100 records; `limit` accepts 1..200 and `offset` is nonnegative. Optional `release`
and `variant` are exclusive exact filters; `q` searches names/edition keys/hashes
(up to 256 characters). Missing fingerprint documents produce an empty page.
Invalid requests return 400, missing cards 404 and malformed documents 500.
Only one named card is read; no whole-catalog scan or file verification occurs.

### Browse with an export profile

Choose **Export preview** beside **Library** in the same browser. Choose ES-DE or
LaunchBox, description language (with English fallback), and images/video, images, cover only, no media or all supported media.
The same draft settings affect the visible game list and opened cards across
platforms. Returning to ordinary browsing restores stored values without losing
the draft. Settings last for this page session; reload starts a new draft.

Export preview shows one selected description with its source/language and only
selected media. Original provider descriptions and evidence are shown in Library
mode, outside the export result.

For LaunchBox, **Regions** beside the main controls sets the preferred version
order with checkboxes and ↑/↓. The menu offers other known catalog regions;
unselected regions remain eligible. With no preference, equal versions use
alphabetical order. Save profile writes `launchbox.regions` in this order. The
automatic Edition previews the preferred catalog release, while an explicit
Edition still wins. Final primary selection depends on available ROMs; existing
native cards keep their main launch. ES-DE does not use this LaunchBox policy.

**Advanced** contains title mode, description/media scope, media type checkboxes
and visual source lists. Media types reflect the chosen frontend; LaunchBox also
offers cartridges, discs, box spines, banners and icons. A checked role needs an
eligible local asset; it does not download missing artwork. Switching to ES-DE
removes LaunchBox-only roles from a custom draft. Default presets are unchanged.

**Artwork** is available both in native export setup and the compact preview.
Native setup offers Loaded profile priorities, Original images first and
Reconstructed images first. Save profile keeps a named policy in this library;
Download YAML downloads its validated current policy.
The compact preview offers Auto, Originals first and Reconstructions first. Auto retains
existing priorities. The other choices rank explicit filename artwork labels
inside regional priority, before source and format, and fall back when that kind
is unavailable. Video/manual rules are unaffected. Save profile writes ordinary
`selection.media` rules with `variant` order/`variants` lists, so CLI/API export
uses the same policy. This does not assess image quality or remove a case/spine.

Each selected tile in **Media** shows its labelled artwork type and one selection
reason. A sole eligible file needs no expanded explanation. **Alternative** shows
only the nearest usable comparison filename when one exists. The Go selector produces this explanation from the same ranked
candidates; the browser does not rank artwork. File numbers break ties only after
the configured criteria. Reviewed exact-file overrides retain precedence.
Checkboxes enable sources; up/down buttons set priority. Defaults come from the
catalog. Names registered in root `source-policies.yaml`, discovered in already-read
platform summaries or observed on the opened card are also offered, including
`gamelist.<collection>` with the label `Imported gamelist: <collection>`.
The label format is built into the UI; collection names come from catalog data.
`/api/export-options` reads the registry without walking games or media. Sources
from summaries already loaded by browsing accumulate in memory. An opened card's
media is enumerated for its gallery. A registered source need not have eligible
media on the current card. Discovery does not automatically enable a source.
Reload after a new import to refresh the registry. Reset
restores catalog order. Disabling every source deliberately disables automatic
provider selection; explicit saved catalog overrides still take priority.

**Edition** selects a release or variant for the opened card;
this does not create a per-card policy. Variants show title, language, author and
version; identical labels get a short ID suffix, while selection retains the full
stable catalog key. The result says which fields/media changed,
or explicitly reports equal selected output. Whole-game descriptions, shared
artwork and saved overrides can legitimately stay the same between releases.
A declared default or sole release is selected initially. Multiple releases without an explicit default remain game-scoped until
an edition is chosen. Selected fields expose source/language/donor provenance;
missing local media remain visible. IBM PC/ScummVM retain their export exclusions.

The card has an **Overview** and a separate **Raw** section. Raw renders a single-card XML template
with the native ES-DE/LaunchBox renderer and the same selected metadata. `ROM_FILE`,
`/ROM_ROOT` and `SYSTEM` stand in for unavailable launch inputs. Native IDs,
paths, additional versions and merge results depend on actual ROMs/destination.
Selected media destinations appear separately: LaunchBox discovers images by
folder, not XML image tags. Raw is a template for inspection, not an installable
export package.

**Save profile** downloads a new neutral version-1 YAML profile. The usage dialog
shows a CLI preview command with placeholder paths; review that preview and add
`--apply` separately. Frontend, catalog/API origin, ROM roots and destination stay
command inputs. Existing-profile import, web editing and direct web application
are not included.

This is a catalog metadata/media projection using the actual Go export selectors.
It does not verify ROM identity, input-specific title disambiguation, existing
native metadata/merges, emulator readiness or final packages. CLI export with the
actual ROMs/destination remains the exact preview/apply workflow. Frontend choice
sets supported media roles, native Raw layout and CLI usage. Selection rules remain
shared; LaunchBox-only roles require that adapter.

The browser computes only the displayed list page and opened card. Requests are
cancellable; mode/profile changes do not trigger a whole-catalog media scan. Return
to a platform, re-enter Export preview or reload to refresh external catalog changes.
No acquisition database is opened, media payloads are not read during selection,
and video opens only on explicit play.

`POST /api/export-preview` is a read-only computation (64 KiB maximum JSON body).
It accepts `platform`, up to 32 explicit `games` objects (`folder`, optional
`release` or `variant`) and `settings`. Required settings are `language` and
`media` (`all`, `images`, `cover`, `none`, `expanded`, `custom`); `target` defaults to ES-DE. Optional
`title_mode`, `description_scope`, `media_scope`, `metadata_sources`,
`artwork_sources`, `video_sources`, `media_roles` and `artwork_preference` match the compact controls.
`artwork_preference` accepts `auto` (default), `original` or `reconstructed`.
`launchbox_regions` is an ordered list of up to 32 region names; an empty list
clears priority. `/api/export-options` supplies canonical `regions` menu choices
without scanning the catalog.
`media_roles` replaces the preset roles when supplied; `[]` excludes all media.
`custom` requires this array. Unknown/duplicate/frontend-incompatible roles fail
validation. Top-level `include_raw: true` adds per-card `raw.xml` and
`raw.media_paths`; list requests omit it. The response
contains `target`, `profile_yaml` and per-card `preview` or `error`.
`preview.media_reasons` maps selected roles to labelled kind, summary, context,
priority order and an optional compared filename. These presentation fields are
not added to native export/consumer identity or media proofs. Omitting games
returns only the profile. Invalid requests/policy return 400; malformed/missing
cards are isolated. No server paths, output jobs or filesystem writes are accepted.
Omitted source lists use catalog defaults; explicit empty source lists disable
automatic providers for that category. `GET /api/export-options` returns actual
catalog defaults, `available_sources` from the source registry and `media_roles`
per frontend without scanning games or media.
The endpoints and wire schemas are also documented at `/docs`.

`GET /v1/platforms` returns actual catalog folders, `schema_version: 1`,
`mode: catalog`, `system`, `supported`, `aliases` and optional `reason`/
`game_binding`/`name_binding`. `name_binding` advertises metadata lookup by a
complete release name for files/folders, independently of ES-DE launch readers.
`game_binding: true` in a request explicitly permits unverified metadata.
Optional `name` and `selector_aliases` supply canonical names and accepted selector
spellings for [shared platform selection](platform-selection.md); metadata `aliases`
and lookup support retain their existing meaning. Clients fall back to embedded
names for older servers.
`export_schema_version: 1` and `export_systems` separately advertise frontend readers,
including modern systems and MAME. Optional top-level `export_features` containing
`chd-header-v1` enables bounded CHD export observations and selective hash retries.
Clients retain full CHD hashing when that feature is absent. `/v1/health` returns the last published view
without waiting for active work; it does not establish freshness or completion.

Optional `export_mode: romset-v1` enables [generic ROM-set export](romset-export.md)
for catalog headers without platform registrations. The export endpoint accepts
`kind: catalog` stat observations and preserves their weaker confidence. Older
servers keep their existing advertised coverage. IBM PC/ScummVM remain excluded
from this export path; metadata lookup stays available.

Related disc/digital datasets advertise `catalogs` on the hardware entry.
Lookup through that entry searches the listed datasets together; an explicit
member folder keeps its own scope. Wii/Wii U, DSiWare, PS3 PSN and PSP Minis remain
separate DATs. Cross-dataset collisions stay ambiguous. This does not add launch
readers for formats listed only under `name_binding`.

`POST /v1/lookup` accepts client observations:

```json
{"platform":"Sega - Game Gear","inputs":[{"rom":"retail/Example.zip","outer":{"size":123,"sha256":"<64 hex>"},"payload":{"size":256,"sha1":"<40 hex>","sha256":"<64 hex>","md5":"<32 hex>","crc32":"<8 hex>","member":"Example.gg"}}]}
```

The response uses the Selection contract, with coverage reasons for empty results.
`rom` is a relative identity, never a server path. Cartridge proofs must agree
with one release; explicit `game_binding: true` also permits a unique title/alias
match. The client must establish and recheck the actual outer-file/payload relation.
The lookup does not prove ROM ownership or supply native frontend IDs.

`POST /v1/provider-ownership` takes a catalog `platform` and returns cross-card
provider claims from its complete lookup scope and the catalog revision. It
reads card metadata only and reuses the index until the catalog revision changes. A client can pass that
`revision` to `POST /v1/lookup` to keep matching and provider filtering on
the same catalog revision. A stale revision returns HTTP 409.

Requests are limited to 32 MiB. The importer batches 100 native games by default,
without a collection ceiling. One metadata index and selected stat-bound asset
hashes are cached in memory; source documents remain pinned. Selected artwork is
hashed lazily, so lookups may take minutes; there is no five-minute response
limit. Memory use follows selected data, not all catalog media. Source/API errors
fail planning rather than becoming unsupported-platform skips.

## Metadata-only cartridge hashes

These systems use bounded raw/ZIP payload observations independently of launch
readers. The raw formats listed below are hashed as stored, without header
stripping, byte swapping or interleaving conversion.

| Catalog platform | `system` | Raw payload extensions |
| --- | --- | --- |
| Nintendo Satellaview | `satellaview` | `.bs` |
| Atari 2600 / 5200 | `atari2600` / `atari5200` | `.a26` / `.a52` |
| Atari Jaguar (J64) / Lynx (LYX) | `atarijaguar` / `atarilynx` | `.j64` / `.lyx` |
| WonderSwan Color | `wonderswancolor` | `.wsc` |
| MSX / MSX2 | `msx` / `msx2` | `.rom` |
| PC Engine / TurboGrafx-16 | `pcengine` | `.pce` |
| Nintendo DS | `nds` | `.nds` |
| Virtual Boy | `virtualboy` | `.vb` |
| Sega Beena | `beena` | `.bin` |
| Sega 32X | `sega32x` | `.32x`, `.bin`, `.md`, `.gen` |

Matching uses catalog size and hashes, so renamed or dated filenames can select
the exact DAT release. ZIP payloads use the same extension rules.
An unmatched payload remains unmatched even with `game_binding: true`; it is not
replaced with a title-only guess. Unsupported formats may still use the existing
explicit complete-name observation path.

These metadata observations do not add an ES-DE launch/export reader. The
`export_systems` capability remains the separate launch contract. Use matching
current builds of the server and native importer when a new observation system
is introduced.

## Complete-name precedence

Complete catalog release names and aliases are compared first, preserving word
boundaries and punctuation (apart from case and repeated whitespace). Thus
`Ys I & II` cannot collapse into `Ys III`. Compact spelling remains a fallback
when there is no complete-name match; compact collisions remain ambiguous.
This applies to CHD metadata, catalog names and local/network export name binding.
A name match still supplies metadata evidence only. With `game_binding: true`,
a single CHD can fall back to a unique game title, explicit `aliases` entry or
`alternate_titles` entry after release-name lookup. Conflicts remain ambiguous.
Game aliases do not supply the edition or slot evidence required for packages.

## Catalog names for other formats

For schema 2 cards, a complete release key identifies the edition and
release together. In a single CHD observation it selects only the metadata
basis. The MAME short name must match the release's authority entry exactly
and have a snapshot. A title, a filename-only fingerprint or a variant name
alone cannot authorize this binding. An unsuccessful payload hash comparison
does not fall back to this path.

With `game_binding: true`, a `catalog` observation accepts any regular file or
folder whose complete name uniquely identifies a catalog release. No region,
revision or square-bracket label is discarded. It contains `kind: name-stat-v1`,
`directory` and sorted `files` (`name`, `size`, `mtime_ns`); `outer.sha256` and
`payload` hashes stay empty. Native consumers recheck these facts before writes.
This supports metadata for RVZ/WUX/ISO, other cartridge archives and installed
folders without inventing format or dump verification. Same-edition numbered
disc folders can use explicit member names. Translations need their own prepared variant binding.

MAME uses exact `authority.entry_name` identifiers with current `mame` source and
snapshot evidence. Underscores remain significant; internal component filenames
do not compete with a set identifier.
Set version, members, BIOS/parent/CHD completeness and gameplay remain unverified.
Missing or ambiguous source names are reported, never guessed. This capability
does not add ES-DE launch readers; `export_systems` is a separate contract.

PSP CHD metadata uses `system: psp` observations with `game_binding: true`.
A standalone 2048-byte-sector UMD header can select one Redump metadata basis
by declared raw SHA-1 and logical size, including renamed files. The response
keeps `release` empty and records `metadata_release`; it proves no payload hash
or dump integrity. Conflicts and unprepared translations stay unresolved. PSP
Minis need their separate No-Intro DAT and Minis provider mappings (LaunchBox
`Sony PSP Minis`, ScreenScraper system `172`). Enrich them separately before
combining with UMD cards. This metadata reader adds no ES-DE launch/export support.

## ES-DE projection from client observations

`POST /v1/export` uses the local exporter. Required fields: `platform` (catalog
folder), `system` (advertised ES-DE ID), `inputs`. Optional fields: YAML `profile`,
`catalog_snapshot`, `revision`. The CLI `export --api` builds these observations;
see `/docs` for full schemas.

Input `kind` is `payload`, `disc` (when advertised), `arcade`, `playlist`, `serial`,
`catalog` (generic ROM sets) or `unsupported`.
Payloads contain whole-file or single cartridge ZIP-member hashes. Playlists carry
up to 32 ordered CHD/ISO members; PS3 descriptors carry a bounded serial. ROM
bytes are not uploaded and client paths are never opened on the server.
Name/arcade matches remain weaker than payload proof.

The response contains `schema_version`, catalog/profile `revision`, `plan` and
selected `assets` keyed by logical catalog path. Assets expose same-origin URI,
size and SHA-256 without server filesystem roots. Clients pin the revision,
derive output paths and verify downloads. Finalize display names across all
batches of one system using `title_context`; see [display names](offline-export.md#display-names).

Limits: 32 MiB body, 1,000 launches and 1 MiB profile per request. The CLI batches
100 launches without a collection ceiling. Invalid JSON, unknown fields and
oversized requests return 400. Projection/source conflicts return 409 JSON
`{code, message}`: `snapshot_required` for unresolved MAME snapshot selection,
otherwise `export_unavailable`. `/v1/lookup` retains its stricter proof contract.

Selected deflated media uses seekable OS temporary files: up to 1 GiB/eight idle
members plus active readers. Budget temporary disk space, especially with tmpfs.
Stored video members seek in place. No frontend installation or catalog edit occurs.

### Bounded CHD export observations

With `export_features: [chd-header-v1]`, export accepts `kind: disc`, an empty
`proof` and one ordinary CHD v5 `disc` header/stat observation. Playlist `parts`
can mix these with existing fully hashed `payload` members. The same shared
resolver handles local and API export; consumer `/v1/lookup` is unchanged.
Export-only qualified optical game associations use existing `game-name` records
with an empty `release`/`variant`, observed `title_context` and an explicit metadata
basis. Saved catalog/provider aliases and unique shortened modified titles do not
become verified release or variant identities. Directory M3Us may retain these
members only when the complete observed edition keys agree after removing Disc.

[Separately published add-ons](catalog-v2.md#separately-distributed-add-ons)
are inventory only. Export can report `addon_for` and an `addon` candidate
with its own card and qualified owner. Such inputs are `unsupported` for
game export and carry no game binding or launch media. Inspect the reason
for weak evidence. Consumer lookup cannot supply a game snapshot for
these inputs. Browser metadata previews omit launch XML.

For [single-slot releases](catalog-v2.md#one-disc-shared-by-two-editions)
and [optional sets](catalog-v2.md#optional-disc-slots), `/v1/export`
returns `disc_coverage`. A standalone image can match by `disc-hash`
or `disc-chd-header`. The latter can also identify an original CHD
playlist member. The client checks coverage against observed input counts,
slot numbers and required positions. Consumer `/v1/lookup` still needs
`game_binding` for CHDs. It returns an original set's metadata basis
with no direct release proof. The CHD folder observation format still
requires a consecutive sequence of at least two files. For an individual
image, supply its file path.

A header-only record returns its unchanged `disc`, physical size and metadata
binding, without `payload`, `sha1` or an invented verified-dump claim. Bounded
playlist members retain their own `disc` facts and empty SHA1. The client checks
all observations again before apply, including headers even when size/mtime stay.

If a possible same-size whole-container fingerprint needs bytes, the provisional
record is `unmatched` with `hash_required` listing only observed CHD input paths
(or that playlist's observed members). It has no selected game or assets. The
client validates the complete request, hashes only those files locally and retries
with `kind: payload` under the same revision/profile. The final record retains
container/header conflicts. Neither pass uploads ROM bytes or opens client paths
on the server. Old clients still send fully hashed observations; old servers keep
the existing protocol when they do not advertise the feature.

## Prepared variants

The shared resolver supports explicit `variants`/`based_on` and exclusive variant
fingerprints. Records use `variant` and `variant_info`; `release` stays empty for
a derivative. `based_on` is optional: without an exact terminal base, the variant
inherits ordinary game metadata. `metadata_release` then identifies the game's
selected metadata default rather than an original-disc identity, and inherited
fields/media use `selection: game`. Explicit bases retain their existing behavior.
Inherited fields/media retain `from_release`; explicit derivative overrides use
`from_variant`. `variant_binding` in platform capabilities advertises this path.
Full named catalog association still requires `game_binding: true` and is weaker
than payload proof. See [the preparation guide](catalog-variants.md).

Export input observations may include `disc` alongside an actual CHD container
payload proof. It carries the observed header; the response preserves both and
labels any combined-hash variant association separately. Clients verify that the
server did not alter either observation. No caller ROM path is opened by the API.

## Optional platform index

`platforms/<platform>/_index.sqlite` is an optional, disposable index of normalized
names, fingerprints and document digests. It contains no full cards, media or
absolute paths and may travel with a platform or be omitted from exports.

Local export uses this same index and reports rebuilt entries as `reindexing`.
A missing or outdated-format index is built on first lookup/export. Later loads compare metadata file
size/mtime/layout at 100 ns timestamp precision across Linux, Windows and SMB.
Only changed/new bundles are parsed; deleted games are removed. Unchanged packs
need no ZIP reads during this pass. Selected cards are loaded and independently
SHA-checked before response. Logs report cached/rebuilt games.

Index writes do not change catalog payloads. Unwritable/unusable indexes fall back
to source reads; malformed rows rebuild individually. Delete the index to rebuild
it. Stat checks cannot detect equal-size edits preserving mtime: rebuild after
such edits. Selected-document SHA checks still apply.

Read-only catalogs can use prebuilt indexes or a writable directory via
`--lookup-cache-dir /cache`; `--lookup-cache-dir -` disables persisted indexes.
Only one platform index stays in memory; returning to another reuses disk summaries.
Source media names are enumerated once per selected game within a lookup/export
request, including repeated inputs and variant ancestors. The inventory is
released after every request, including errors; separate API batches enumerate
independently. Ordinary filesystem additions become visible on the next request
without a revision update. Selection still checks current file paths, types and
sizes, so deleted or empty candidates can fall back within the same request.

Parsed card documents and media-style maps are released after each lookup;
compact names, fingerprints and source digests remain indexed.

## Automatic updates

Normal CLI writes refresh each touched platform index once at completion, including
partial writes that return an error. Index persistence failures produce a nonzero
exit without undoing payloads already written.

The command then atomically replaces `<data-root>/_catalog-revision`.
`/v1/lookup`, `/v1/export` and `/v1/platforms` detect it, reload headers/profile and
clear resolver/file caches. They also detect configured profile/sources edits.
Normal updates require no restart; health and asset requests do not reload.

Run catalog writers and consumer imports sequentially. External ZIP/YAML edits
require a reviewed API restart because they publish no marker. After interrupted
finalization, resume the operation or review the catalog and restart. Fixed
selections always need a reviewed restart. Markers/indexes are disposable;
ZIP/YAML remains authoritative, including on read-only API mounts.

## CHD game observations

Catalog lookup accepts `disc` with `kind: chd-header-stat-v1`, `directory` and
ordered `files`. Each file carries basename, physical size, nanosecond mtime and
the actual 124-byte CHD v5 header as hex. `outer.size` sums container sizes;
`outer.sha256` and payload hashes are empty. Header/embedded hashes and stat facts
are never treated as whole-file SHA-256 or Redump track proof. Native
`romm inspect-inputs` generates this transport; upgrade API/CLI/importer together.

Supported inputs are self-contained CHD v5 files or folders of 2..32 CHDs numbered
Disc 1..N. A folder needs one edition stem, no extra files, missing/duplicate
numbers or additional catalog discs. Every title must resolve to one card;
compacted folder labels supply no identity. Mixed, incomplete, ambiguous and
unsupported inputs are skipped. Prepared standalone translated CHDs can use an
explicit variant combined-SHA1 fingerprint; these return `variant-chd-header`
with inherited base metadata, separate from payload/Redump verification. Other bindings
are always `game-name`, without a proven release/dump. Profile/provenance still
controls metadata/media selection. Complete release names take precedence over
shared game-title aliases; they select an unverified metadata basis and keep
`release` empty. A conflicting complete name remains ambiguous.

Before apply, the importer rechecks native paths, headers, sizes and mtimes without
hashing/decompressing entire CHDs. This detects ordinary library drift, **not
integrity**: same-size/same-mtime/header edits are invisible. Verify CHDs separately
when required. Raw/ZIP cartridge and other frontend export defaults are unchanged.

## Optional access protection

Local servers require no authentication by default. Set `ROMMETA_API_TOKEN` for
shared protection; a nonempty token must be at least 32 characters. Supply it via
environment/secret storage, never a URL or argument.

Protection covers browser, metadata, health and media routes. Consumers send
`Authorization: Bearer <token>`; browsers can use HTTP Basic with username
`rommeta` and that token as password. There are no accounts, roles or sessions.
Documentation/static assets, including the shared favicon, stay public so Swagger can acquire credentials.
Use TLS outside a trusted network.

## Fixed-selection mode

### Start a system snapshot

Supply both selection flags instead of catalog lookup:

```shell
rom-meta serve --data-root /catalog --rom-root /selection --platform gamegear
```

This creates one immutable API selection while retaining browser access.
`--limit 0` (default) includes all candidates; positive limits sample and negative
limits fail. `--match` filters configured ROM paths. Clients cannot select roots;
input/profile/catalog changes require a reviewed restart.

Only exact single-file payload matches are included. Unsupported, unmatched,
ambiguous or name-only candidates normally abort startup. `--skip-unmatched`
retains exact matches and records rejected paths/status/reasons in digest-bound
`coverage`. `coverage.considered` counts supported-reader candidates within the
configured roots/limit, not every file. Exclude firmware/support roots yourself.

There is no 1,000-input or 64 MiB response ceiling, but snapshots/plans reside in
memory. RAM, staging space and startup time depend on selection size.

Startup reuses payload size/SHA1/SHA256/MD5/CRC32 and ZIP member evidence; ZIPs also
receive an outer SHA-256. Regular ROM inputs are bounded to 32 GiB, independently
of the 512 MiB asset bound and existing platform limits. Game Gear accepts its own
catalog-proven SMS-mode `.sms` dumps without a Master System lookup. This does not
provide arbitrary optical, raw-track or multidisc proof.

Wait for `/v1/health` (authenticated if protected). Enumeration and selected-media
hashing complete before HTTP starts; follow logs rather than repeatedly restarting
slow preparation. Only selected cards' registered media is hashed; `_fold`,
arbitrary trees and symlinks are excluded. Review selected media bytes as well as
card counts. Later requests do not rehash every video.

## Contract v1

| Route | Response |
| --- | --- |
| `GET /v1/health` | Contract version, input/card counts and snapshot digest |
| `GET /v1/selection` | Resolved inputs, policy, original source documents, fingerprints and registered media refs |
| `GET /v1/assets/{id}` | One registered local asset; HEAD/Range supported |

Fixed-selection mode accepts GET/HEAD only. It exposes no writes, arbitrary paths,
query tokens, credentials endpoint or provider proxy. Snapshots contain no native
RomM IDs/DTOs, output directory or ES-DE layout.

`inputs` retain resolver records, outer size/SHA-256 and payload proof. `cards`
include parsed data and exact UTF-8 YAML with original size/SHA-256, preserving
leading-zero checksums and other lexical values. Source credentials/configs are
never served.

Assets expose kind, actual source, region/language/variant, relative catalog path,
size, SHA-256 and opaque URI. Provenance is separate from a consumer's chosen role;
registered URIs cannot address arbitrary files.

The digest pins the snapshot. Selection reads rehash small source documents;
ROM/assets use captured file identity, size, mtime and containment/open-file checks
instead of rehashing videos/discs on each request. These checks assume immutable
sources and miss same-size/same-mtime edits. Consumers must verify actual input
and download digests before apply. Detected drift returns 409; review changes
before refreshing.

## Container build

Cross-build a static Linux binary at `bin/linux-amd64/rom-meta`, then use
`docker/Dockerfile.api`. The image runs as UID/GID 568. Read-only catalog,
optional profile/selected-ROM mounts and an optional token suit browsing/export.
For `--edit`, make only the catalog mount writable and grant the service user
appropriate catalog filesystem permissions; retain a read-only container root. It needs no
RomM database or Resources access.

The image sets `GOMEMLIMIT=1536MiB` for a 2 GiB container. Override it for other
runtime limits, leaving space for non-Go memory and temporary files; see the
[Go memory-limit guide](https://go.dev/doc/gc-guide#Memory_limit).

Use prebuilt indexes, a writable cache mount or disabled persistence. Deflated
media also needs writable temporary space: the scratch image has no default
`/tmp`. For example, mount `--tmpfs /tmp:rw,nosuid,size=2g`, budgeting its memory,
or use disk-backed storage. `.dockerignore` excludes Git, catalogs and private
scratch/environment files from the prebuilt-binary build context.

## Cover style evidence

Cover assets expose `style`, `style_evidence` and bound provider `source_type` when
available. Saved LaunchBox front categories and ScreenScraper box-2D supply naming
provenance; missing/ambiguous evidence stays unknown. No pixel/ratio guessing,
image transformation or foreign attribution occurs. Style and regional tie
preference are profile opt-ins; see [cover selection](cover-refresh.md).

## OpenAPI and interactive documentation

`/openapi.json` serves OpenAPI 3.0.3; `/docs` serves embedded Swagger UI. Schemas
come from JSON structs, with constraints/examples added for endpoint semantics.
Catalog mode documents lookup/platforms/export; snapshot mode documents selection.
Both include browser routes and asset HEAD/Range.

**Try it out** sends real requests to this origin without CORS or another service.
In protected mode, **Authorize** accepts the token without `Bearer`, or HTTP Basic
credentials. Authorization stays in page memory. Swagger UI 5.34.0 and its
assets/notices are vendored; no CDN or external validator is used.

## Browser workflow endpoints

Editable serve uses server-owned operations: closing the browser does not cancel
accepted work. Operations and queues are held in memory until server restart.
`POST /api/catalog/enrichment-plan` accepts either `platform` or `platforms`, selected
source/type jobs and optional `concurrency` (0 for configured defaults, 1–32 for
an override subject to provider limits). `POST /api/catalog/enrichment-start` accepts the
reviewed operation/revision into a FIFO queue. Queued tasks wait for web or CLI
writers, revalidate source settings, and start automatically. Catalog changes
from earlier acquisition do not invalidate them. A queued operation can be dismissed;
an actively running operation cannot.

`POST /api/catalog/enrichment-retry` takes an operation `id` and zero-based `task`
index. It queues one failed, incomplete or skipped stage with its original
source/type/platform and concurrency, using current validated settings and normal
reuse rules. Repeated requests return the same child operation while it remains
in Operations. Use Retry on that child for another attempt. No force overwrite
or automatic retry loop is enabled.

Native web export prepare/review/apply can overlap one enrichment operation only
when their catalog platform scopes do not intersect. Export aliases and family
datasets use the exporter's normal resolver. All-platform export and other writers
remain exclusive; two exports are serialized. The shared process-owned catalog
lock remains held until both operations finish, so CLI writers cannot race them.
Single-platform plans check platform revisions and configuration; unrelated fetch
completion does not invalidate them. This exception applies within one serve
process, not independent CLI processes.

`GET /api/export/profile?target=es-de` (also `launchbox`) returns resolved library
policy and reusable YAML. Native export plans retain this effective policy.
The operation response includes only unresolved/uncertain input issues for review;
the downloadable full plan includes every scanned input. `POST /api/export/review`
accepts an operation ID, revision, excluded issue input IDs and optional
`bindings`: each has `id`, catalog-relative `game`, optional `release` and
`game_revision`. GET `/api/export/match-options` takes the operation `id`,
`revision` and `input`; `q` searches same-platform game folders in pages of
40 with `offset`. Supplying `game` instead returns its title, release keys and
SHA256 revision for selection. Both routes require editable mode.

Unknown translated payloads may have export-only `suggestions` containing
`game` (catalog-relative path) and `title`. They remain `ambiguous`, even for one
suggestion, without a game/release/variant binding. Full normalized titles and
aliases qualify; series prefixes alone do not. The browser obtains the current
card revision through match-options and asks the owner to confirm a game-only
manual association. Exact fingerprint matches and consumer lookup are unchanged.

Review rebuilds native output from the retained scan without destination writes
or ROM payload reads. Manual choices have `matched_by: manual` and never create
fingerprints or persistent bindings. Selected card revisions, platform scope and
ROM guards are checked; unsupported inputs cannot be overridden. Omit a binding
to restore the original automatic result. A binding and exclusion cannot target
the same input. Reviewed choices remain in Operations and the downloadable plan
after browser reconnection, for this operation only. Apply accepts only the
resulting reviewed revision and rechecks the selected documents.
See interactive [OpenAPI documentation](#openapi-and-interactive-documentation)
for request schemas and [browser workflows](catalog-editing.md) for the UI.

Profile editing uses read-only `POST /api/export/profile` with `target` and either
`profile_yaml` or a structured `profile`. It returns validated `profile_yaml` and
resolved `profile` using the CLI policy validator. It neither scans ROMs nor writes
files. `POST /api/export-preview` also accepts optional `profile_yaml`; when present,
that exact policy replaces compact controls (only `settings.target` selects the
frontend). This keeps the separate preview tab and native plan on the same policy.

Saved profiles use `GET/POST /api/export/profiles` in editable mode. GET returns
`revision` and `profiles`; POST accepts `revision`, a `profile` with `id`
(empty for new), `name`, `target` and `profile_yaml`, and optional `delete`.
Names are unique ignoring case. Validation, revision checks and the shared writer
lock precede atomic storage in `config/export-profiles.yaml`. Profiles referenced
by a saved destination cannot be deleted. Destination requests may use
`profile_id`; older inline policies remain supported. Preparing an export freezes
the resolved profile, so later saved changes cannot alter an accepted plan.

## Browser statistics reference

The browser links to `/api` and `/docs`. Stats accepts optional `platform` and
`stream=1`. Streaming emits newline-delimited `progress`, then `result` or `error`;
a failure after streaming starts uses HTTP 200 with an error frame.

Stats defaults to one platform. Full scans are explicit and may be expensive.
Cancellation stops between bounded game batches after in-flight filesystem calls.
No writable acquisition cache or media payload scan is involved.

Prepared CHD variants can enter `/v1/lookup` with explicit `game_binding: true`.
The response retains `variant-chd-header` and its bounded observation; it does
not assert raw payload integrity or original-release verification. Matching
native consumers keep derivative provenance separate from original provider data.

## Explicit release names

A release can declare `aliases: ["Alternative complete filename"]` for a reviewed
local spelling. Lookup uses these exact normalized names and retains the original
release key and DAT authority. Aliases identify an edition by name, not by hash;
`game_binding` remains required for catalog name/stat inputs. Colliding aliases
remain ambiguous, and other regions/revisions are not inferred. For example:

```yaml
releases:
  "Example (USA, Canada) (v02.00)":
    aliases: ["Example (USA) (v02.00)"]
```
