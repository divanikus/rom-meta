# Catalog browser and API

Use `/v1` for consumer integrations and `/api` for the browser.
[OpenAPI](#openapi-and-interactive-documentation) lists request schemas.

[Access](#optional-access-protection) · [Lookup](#catalog-lookup) · [Export](#es-de-projection-from-client-observations) · [Fixed selections](#fixed-selection-mode) · [Browser endpoints](#browser-workflow-endpoints)

## Serve a complete catalog for native-inventory lookups

```shell
rom-meta serve --data-root /catalog
```

Catalog mode starts on `127.0.0.1:8787` without a ROM mount.
Use `--addr` to change the address. `--profile` overrides priorities from
`sources.yaml`. Startup reads platform headers/profile, not the full media library.
The browser (`/`), API index (`/api`) and documentation (`/docs`, `/openapi.json`)
share this process. Catalog access is read-only by default. Add `--edit` to enable
[DAT upload/import, card corrections and fold review](catalog-editing.md).
The portable `/v1` consumer contracts remain read-only.

## Optional access protection

Local servers require no authentication by default. Set `ROMMETA_API_TOKEN` for
shared protection; a nonempty token must be at least 32 characters. Supply it via
environment/secret storage, never a URL or argument.

Protection covers browser, metadata, health and media routes. Consumers send
`Authorization: Bearer <token>`; browsers can use HTTP Basic with username
`rommeta` and that token as password. There are no accounts, roles or sessions.
Documentation/static assets, including the shared favicon, stay public so Swagger can acquire credentials.
Use TLS outside a trusted network.

## Native card compatibility

See the [schema 2 workflow](catalog-v2.md#use-native-cards-in-a-trial-catalog).
Records and manual choices can qualify a release with `edition`.
Manual targets list `editions` and `variants`. The unqualified list omits
duplicate release keys. An unverified filename can supply scoped suggestions
on a skipped lookup input. It never supplies a verified input. Provider
ownership includes observations stored on editions and releases, counted
once per card for each provider ID and claim type.

## Catalog lookup

| Request | Purpose |
| --- | --- |
| `GET /v1/health` | Last published view. Check jobs separately for completion. |
| `GET /v1/platforms` | Catalog folders, aliases, lookup bindings, export systems and features |
| `POST /v1/provider-ownership` | Cross-card provider claims and revision for one lookup scope |
| `POST /v1/lookup` | Selection and skipped inputs for the submitted observations |

Use `selector_aliases` for [platform selection](platform-selection.md).
A hardware entry can list related `catalogs`. Select a member folder to
narrow the search. Cross-dataset collisions stay ambiguous.

`name_binding` advertises name lookup. `export_systems` advertises launch
readers independently. `export_mode: romset-v1` enables [generic ROM sets](romset-export.md).
Without `chd-header-v1` clients hash full CHDs.

Send client observations in batches up to 32 MiB. Pass the ownership
`revision` to lookup for a consistent view. A stale revision returns 409.

```json
{"platform":"Sega - Game Gear","inputs":[{"rom":"retail/Example.zip","outer":{"size":123,"sha256":"<64 hex>"},"payload":{"size":256,"sha1":"<40 hex>","sha256":"<64 hex>","md5":"<32 hex>","crc32":"<8 hex>","member":"Example.gg"}}]}
```

The response uses the Selection contract, with coverage reasons for empty results.
`rom` is a relative identity, never a server path. Cartridge proofs must agree
with one release; explicit `game_binding: true` also permits a unique title/alias
match. The client must establish and recheck the actual outer-file/payload relation.
The lookup does not prove ROM ownership or supply native frontend IDs.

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

Recheck the file and payload before applying metadata. These extensions
add lookup support only.

## Complete-name precedence

Try a complete release name and its aliases before game titles. Keep
region, revision and bracketed labels. Multiple qualified owners remain
ambiguous. A failed payload comparison cannot fall back to a name.

## Catalog names for other formats

With `game_binding: true`, a `catalog` observation accepts a file or
directory with a unique complete name. Send `kind: name-stat-v1`,
`directory` and sorted `files` with `name`, `size` and `mtime_ns`.
Leave outer and payload hashes empty. Recheck before writing.

MAME requires exact `authority.entry_name` including underscores and a
current snapshot. A set name cannot prove version, dependencies or contents.

A PSP UMD header (2048-byte sectors) can select a Redump basis by raw SHA-1
and logical size. `metadata_release` identifies the basis. `release` stays
empty. PSP Minis need a separate No-Intro DAT and provider mappings.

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

Budget temporary space for deflated media (up to 1 GiB or eight idle
members plus active readers). Stored video seeks in place.

### Bounded CHD export observations

With `chd-header-v1` send `kind: disc`, empty `proof` and the CHD v5
header/stat observation. Playlist parts may mix these with hashed payloads.

- Header-only results carry `disc` and physical size. Recheck even if
  size and mtime match. `disc_coverage` reports required and optional slots.
- For `unmatched` with `hash_required`, validate the paths against submitted
  inputs. Hash only the requested files locally and retry as `kind: payload`
  with the same revision and profile.
- A `game-name` association selects metadata only. [Add-ons](catalog-v2.md#separately-distributed-add-ons)
  return `unsupported` for game export. No ROM bytes are uploaded.

## CHD game observations

Catalog lookup accepts `disc` with `kind: chd-header-stat-v1`, `directory` and
ordered `files`. Each file carries basename, physical size, nanosecond mtime and
the actual 124-byte CHD v5 header as hex. `outer.size` sums container sizes;
`outer.sha256` and payload hashes are empty. Header/embedded hashes and stat facts
are never treated as whole-file SHA-256 or Redump track proof. Native
`romm inspect-inputs` generates this transport; upgrade API/CLI/importer together.

Use one self-contained image or 2–32 files numbered Disc 1..N with one
edition stem and no extras. Lookup needs `game_binding`. Verify CHDs
independently. Changes preserving size, mtime and header are invisible.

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

`platforms/<platform>/_index.sqlite` caches names, fingerprints and digests.
Missing or outdated indexes rebuild on demand. Changed entries use size,
mtime and layout. Rebuild after equal-size edits that preserve timestamps.
Selected documents are SHA-checked separately.

For read-only mounts use a prebuilt index, `--lookup-cache-dir /cache` or
`--lookup-cache-dir -` to disable persistence. Unwritable indexes fall
back to source reads. Media inventories last one request.

## Automatic updates

CLI writes refresh touched indexes and publish `_catalog-revision`.
Lookup, export and platform requests reload settings and clear caches.
Index errors can follow a successful write. Inspect before retrying.
Run writers and imports sequentially. Restart after external file changes
and whenever a fixed selection changes.

## Fixed-selection mode

### Start a system snapshot

Specify both selection flags to pin a snapshot.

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

Snapshots stay in memory. Budget for the selection and selected media.
Regular ROMs are limited to 32 GiB and assets to 512 MiB. Wait for
`/v1/health` after enumeration and hashing.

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

Build a static `bin/linux-amd64/rom-meta` and use `docker/Dockerfile.api`.
UID/GID 568 needs read access to the catalog and write access for edits.
Keep the container root read-only. Mount writable temporary space for
deflated media and a cache if required. The image sets `GOMEMLIMIT=1536MiB`
for a 2 GiB container. Include tmpfs in the memory budget.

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

`POST /api/catalog/fold-plan` accepts `platform` or 1–256 distinct
`platforms`. Explicit `games` require one platform. Preview and apply use
group IDs and revisions. All platforms are checked before the first write.

`POST /api/catalog/fold-history` estimates costs. On `POST /api/catalog/fold-apply`,
`history` and `keep_backup` default to false independently. The batch shares
an `operation_id`. Check `result.published` even on 409. Earlier platform
transactions may have committed. Replan only remaining work.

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

`GET /api/catalog` advertises edit access. Use `GET/POST /api/catalog/edit`
for card data and `GET/POST /api/catalog/curation` for named sources.
`POST /api/catalog/edit-preview?scope=card` checks the v2 document pair.
Omit `scope` to validate platform references. Writes require `--edit`
and same-origin requests.

`GET /api/game` returns saved fields, sources, releases, variants and
local media. The [editor](catalog-editing.md) loads fingerprints separately.
Use `history: true` on preview and save to record a change.

`GET /api/fingerprints?platform=<folder>&game=<folder>` returns `fingerprints`,
`total` (filtered), `registered_total`, `offset` and `limit`. Default pages contain
100 records; `limit` accepts 1..200 and `offset` is nonnegative. Optional `release`
and `variant` are exclusive exact filters; `q` searches names/edition keys/hashes
(up to 256 characters). Missing fingerprint documents produce an empty page.
Invalid requests return 400, missing cards 404 and malformed documents 500.
Only one named card is read; no whole-catalog scan or file verification occurs.

### Browse with an export profile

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

### Fetch and export operations

- `POST /api/catalog/enrichment-plan` accepts `platform` or `platforms`,
  source/type jobs and `concurrency` (0 for defaults or 1–32).
  `POST /api/catalog/enrichment-start` queues the reviewed ID and revision.
  `POST /api/catalog/enrichment-retry`
  queues a failed, incomplete or skipped task by ID and zero-based index.
- `GET /api/export/profile` reads resolved policy. POST validates a
  structured profile or YAML. In `/api/export-preview`, `profile_yaml`
  replaces compact policy controls. `settings.target` still picks the frontend.
- `GET/POST /api/export/profiles` reads and writes named profiles by
  revision. Names are unique ignoring case. Referenced profiles cannot
  be deleted. Preparing a plan freezes its policy.
- `GET /api/export/match-options` requires operation ID, revision and input.
  Search with `q` and `offset` (40 per page) or request a game revision
  by folder. Suggestions always require confirmation.
- `POST /api/export/review` rebuilds the plan from its ID, revision,
  excluded input IDs and optional bindings (`id`, `game`, `game_revision`
  and optional qualified release). Exclusions and bindings are mutually
  exclusive per input. Manual choices last one operation. Apply rechecks
  files and selected revisions. See [server export](catalog-editing.md#export-on-the-server-machine).

## Browser statistics reference

The browser links to `/api` and `/docs`. Stats accepts optional `platform` and
`stream=1`. Streaming emits newline-delimited `progress`, then `result` or `error`;
a failure after streaming starts uses HTTP 200 with an error frame.

Stats defaults to one platform. Full scans are explicit and may be expensive.
Cancellation stops between bounded game batches after in-flight filesystem calls.
No writable acquisition cache or media payload scan is involved.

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
