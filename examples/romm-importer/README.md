# RomM server importer example

**Highly experimental:** RomM export has known issues. Results may be incomplete
or incorrect.

A separate one-shot Python consumer of the RomMeta HTTP API. It enriches games
already scanned in **RomM 5.4.1, 5.5.1 or 5.5.2** using native handlers/models, DB/Redis and Resources.
It does not patch the installed application, scan ROMs, fetch providers or move ROM
files. This is a version-specific administrator example, not a general RomM plugin
or stock edit-API client. The Go CLI still supplies JSON input/projection helpers.

For schema 2 cards, use the matching API build. A local disc or a migrated
display default can contribute an individually selected media path. The
importer rechecks the owner and selection before admitting that file.
For a selected cover, a unique donor release in the same edition may
supply that exact file when `selection` is `game` and `from_release`
identifies the donor. Other files in its directory remain excluded. Display
fallback does not associate an unbased variant with a release or provider ID.

## Files and requirements

- `importer.py`: plan/apply/check, batches, receipts and explicit refresh.
- `Dockerfile`: digest-pinned 5.4.1 by default, with 5.5.1 and 5.5.2 build options below.
- Compose/env examples: native mounts, network and user configuration.
- `test_importer*.py`: fake-native tests without a live DB.

Use matching API/CLI/importer revisions. Other native runtimes/schemas fail
preflight; review before upgrading. Preflight checks the actual server heartbeat
before native DB access. The image includes Python/Pillow/RomM.
The job needs DB/Redis, read-only config/ROMs, writable Resources/work and the
native UID/GID. Check ownership instead of recursively changing the library.
Back up native DB/Resources before the first write.

## Native v2 editions and RomM gallery grouping

The API envelope stays at version 1. Its embedded card may use
[RomMeta schema 2](../../docs/catalog-v2.md). The selected record carries
`edition` alongside the existing `release`, `metadata_release` and
`variant` keys where applicable. A name-based disc-set association retains
`matched_by: game-name` and uses `metadata_release` for context. It confers
no hash verification. Filename-only suggestions stay outside the import.

Additional media follows the selected variant chain, release, edition and
shared card folders. Ambiguous or unsafe folder names are excluded, including
collisions involving `legacy_keys`. The same scope check applies to v2
cover and manual selections. Update-mode identity completion stays within
the selected card and edition. The importer keeps independent native ROM
rows and never invents provider IDs to control how the gallery groups them.

Review `edition_grouping_risks` on individual plans. It predicts groups
spanning multiple catalog owners using the selected rows after planned
changes. Rows outside the selection, filters, visibility and user preferences
can change the live result. The prediction changes no IDs.

- [RomM 5.4.1](https://github.com/rommapp/romm/blob/5.4.1/backend/handler/database/roms_handler.py)
  partitions a platform by its first populated identifier in IGDB,
  ScreenScraper, MobyGames, RetroAchievements, Hasheous, LaunchBox,
  TheGamesDB, Flashpoint and Steam order, falling back to the ROM ID.
- [RomM 5.5.1](https://github.com/rommapp/romm/blob/5.5.1/backend/utils/sibling_groups.py)
  and 5.5.2 join versions transitively through shared identities. Two editions with
  distinct IGDB IDs can still group through a shared ScreenScraper ID.
  The [database handler](https://github.com/rommapp/romm/blob/5.5.1/backend/handler/database/roms_handler.py)
  recomputes affected groups when identity fields change.

An isolated 5.5.1 server with MariaDB and seven synthetic files confirmed
two gallery groups of five and two versions for distinct IGDB IDs. Giving
one version in each group the same secondary ID joined all seven. A file
with no shared ID appeared separately. Restoring its missing ID returned
the expected two groups. Check the actual provider fields before changing
an edition or attributing duplicates to catalog membership.

Build for the exact server release. A mismatch between the image and the
server heartbeat stops the importer before database access. Generate new
plans and cover baselines after an upgrade. The separate `arcade-groups`
workflow remains restricted to 5.4.1.

## Prepared translations and other variants

Use matching current API/CLI/importer builds with a prepared
[variant catalog](../../docs/catalog-variants.md). The projector validates
`variants`/`based_on` against source YAML, checks the modified payload's own
fingerprints, and selects provider metadata using the terminal original release.
A different catalog default does not substitute for that base.

Plans retain `providers.derivative` with variant identity, base, evidence level,
language and modification credits. Original provider identifiers refer to the
underlying game; they are not newly assigned translation identities.
Translation date/version/group never replace original developer or release date.
Unsupported native credit/language fields remain explicit provenance.

The automatic translation heading uses the regional original title without
mastering qualifiers from the authority name. The plan labels its
`metadata_release` as a `declared-base` or a `metadata-default` in
`original_edition.scope`. Only a declared base has a `mastering` list when
codes are available. Each CHD member retains its own edition details.
The exact metadata release key and the native filenames are preserved.

Patched payload matches, exact prepared names and declared CHD combined-header
matches retain separate evidence. Header/name association requires
`game_binding: true`; neither asserts payload integrity or original-ROM
verification. No No-Intro/Redump/Hasheous signature flags inherit from the base.
Existing owner fields, provider data and locks follow ordinary fill-only rules.

For numbered CHD directories, every observed member must have a declared variant
identity in the same source game. Plans retain `disc_variants` under the derivative
provenance and use the first member's metadata basis. Each member's source credits
and base remain independent; the group does not assert a coherent patch edition
or complete playable disc set. Unknown or conflicting members prevent an update.

Additional artwork, video and screenshots use shared-card files and the selected
release or prepared variant chain/base. Other release folders are excluded, so
a folded base game cannot borrow an expanded edition’s media. Cover/manual
paths still follow the export profile’s explicit selection.

Variant-owned media precedes its parent variants and original base. Changes are
still planned/applied through the normal importer workflow; preparing or testing
variants does not deploy an image, modify a live catalog or start another writer.

## 1. Build the job image

From the repository root, using the Go version in `go.mod`:

```shell
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/linux-amd64/rom-meta ./cmd/rom-meta
docker build -f examples/romm-importer/Dockerfile -t rommeta-romm-importer:local .
```

For a 5.5.2 server, use the matching image.

```shell
docker build --build-arg ROMM_IMAGE=ghcr.io/rommapp/romm:5.5.2@sha256:2a25d29b01e74189b6d64565a9a71ca4c5bd578a2acf45abdc13477599da7076 -f examples/romm-importer/Dockerfile -t rommeta-romm-importer:local .
```

For a 5.5.1 server, replace the Docker build command above with

```shell
docker build --build-arg ROMM_IMAGE=ghcr.io/rommapp/romm:5.5.1@sha256:9cf791699654b73f94de5bb4d2433561023f2038738e9b484fe531a54980264b -f examples/romm-importer/Dockerfile -t rommeta-romm-importer:local .
```

On Windows set GOOS/GOARCH/CGO_ENABLED in PowerShell, or place the extracted Linux
binary at `bin/linux-amd64/rom-meta`. Build from the repository root for COPY paths.
Catalogs, credentials and native library are not copied into the image.

## 2. Configure the server job

In a separate deployment directory, copy the Compose/env examples to `compose.yaml`
and `deployment.env`. Set native config/ROM/Resources/work paths, network and
UID/GID; make work writable by that user. This defines only the importer job.

Create `private/romm.env` with the installation's actual values:

```dotenv
ROMM_DB_DRIVER=postgresql
DB_HOST=existing-db-service
DB_PORT=5432
DB_USER=existing-native-user
DB_PASSWD=replace-with-current-password
DB_NAME=existing-native-database
REDIS_HOST=existing-redis-service
REDIS_PORT=6379
REDIS_PASSWORD=replace-with-current-password
ROMM_BASE_PATH=/romm
ROMM_SERVER_URL=http://romm:8080
```

Use the native server origin reachable from the job for `ROMM_SERVER_URL`
(default `http://romm:8080`); its heartbeat needs no catalog token. Use actual
driver/ports; an absent Redis password may be empty. If the RomMeta API is
protected, put its shared `ROMMETA_API_TOKEN` (at least 32 characters) in
`private/api.env`. For an API without authentication, create an empty
`private/api.env`; the job sends no Authorization header. Native DB/Redis/RomM
credentials are independent. Keep env files restricted and server-side, with raw
values and no shell quotes/comments. Compose needs
`env_file` `format: raw` to prevent password interpolation. Validate without
printing expanded secrets:

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools config --quiet
```

If a reviewed Hasheous ID spans unrelated titles, set
`ROMM_HASHEOUS_EXCLUSIONS={"Exact native platform folder":[12345]}` in
`private/romm.env`. Plans retain the original provider slots under
`excluded_identity_slots` and omit those identity writes and indirect references.
Direct provider matches still import normally. Generate a fresh plan after a
policy change. Existing native assignments require a separate reviewed repair.

Before planning, checking or applying each selected platform, the importer asks
the catalog API for current provider ownership. RomMeta builds the index from
card metadata across the platform and reuses it until the catalog revision changes. A unique direct owner keeps
its provider ID. Multiple direct owners are accepted only when at least two of
IGDB, ScreenScraper and LaunchBox directly corroborate exactly the same card set.
This permits regional cards of one provider game without using title similarity.
Indirect claimants remain excluded; Hasheous references cannot corroborate
themselves. Other competing claims stay in plan provenance.
The index includes cards outside the current batch. Finish catalog writes before
importing so all batches use one revision. Existing RomM assignments require a
separate review and repair.

Older catalog servers require the legacy `ROMM_PROVIDER_OWNERSHIP` file.
Fixed selections still accept this optional file. Upgrade both images for
automatic refresh.

## 3. Start the catalog API

Run matching `serve` separately, with a token only when protection is enabled. Containerized
catalog/profile mounts can be read-only:

```shell
rom-meta serve --data-root /catalog --profile /config/export-romm-api.yaml --addr 0.0.0.0:8787
```

Use [the profile](../export-romm-api.yaml) and a network reachable by the job
(`rommeta-api` below); use HTTPS across trust boundaries. Catalog mode needs no
ROM mount or per-platform restart. Normal CLI changes refresh automatically;
restart after external catalog edits. See [API limits](../../docs/catalog-api.md).

## 4. Plan, review, apply and repeat

From the deployment directory:

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer platforms
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer plan --platform 'Sega Game Gear' --api http://rommeta-api:8787 --out /work/plan.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer apply --plan /work/plan.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer apply --plan /work/plan.json --apply --out /work/result.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer check --platform 'Sega Game Gear' --api http://rommeta-api:8787 --out /work/check.json
```

Review fields, gaps/ambiguities and media budget. First apply is read-only;
`--apply` stages/verifies media, rechecks source/native state and publishes
sequentially. Use new output names. Do not scan/edit selected games or mutate
the source during apply. `check` is a read-only repeat report, not an apply plan
or integrity scan.

Use `--all`, repeated `--platform`, filename `--match` or per-platform `--limit`.
The API hardware entry automatically includes related disc/digital catalogs
advertised in `catalogs`; no per-game routing is needed. Ambiguous matches are
skipped. Numbered RVZ/ISO disc folders can supply game metadata when every complete
member name identifies the same game and edition, including play/install discs.
This is name-based metadata binding, without dump verification.
Bounded parts are generated without a collection ceiling; keep parent, parts and
receipts together outside Git. After partial failure, fix the cause and create a
fresh fill-only plan. Use receipts/before-values for scoped recovery; do not
replay stale plans or restore a whole DB to undo one row.

See [batch/refresh operations](../../docs/romm-import-guide.md),
[cover review](../../docs/cover-refresh.md) and [identity links](../../docs/igdb-links.md).

## Mapping and limits

- Exact cartridge proof covers nine API families. Other regular files/folders
  use complete catalog release names and stat observations, including MAME,
  RVZ/WUX and other cartridge archives. CHD headers and same-edition disc names
  also provide unverified metadata. No dump/set-version proof is inferred.
  `--all` reports missing source systems and unresolved inputs.
- Imports fill blank supported fields/provider slots and Resources, preserving
  owner data, locks, existing media and library/user bindings. Unsupported roles
  and alternate descriptions remain provenance.
- Source-proven IDs/slugs differ from inferred names. Ambiguities never justify
  guessed identity, grouping or verification.
- Assets/native baselines are rechecked; receipts hash new files. Budget staging
  and derivative space. Publication is sequential, not one DB/filesystem transaction.
- New covers use source-hash subdirectories; unbound legacy files stay intact.
  Generated PNG covers omit embedded ICC profiles; source assets stay unchanged.
- Cover refresh/identity repair require separate review. Retain original bytes and
  receipts. Synthetic tests do not establish gameplay or live manual transfer.

## MAME version groups without reimporting media

After ordinary MAME enrichment, `arcade-groups` can reconcile real provider
identities using the generated import plan and the same official MAME listxml
DAT version. It changes only identity fields and an absent IGDB slug. Existing
ROM paths, files, media, user state and native application code are preserved.

Use the complete platform plan, so provider ownership includes other versions.
Both the DAT and plan must be available inside the job's mounted directories:

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer arcade-groups plan --platform 'Arcade' --api http://rommeta-api:8787 --source-plan /work/plan.json --dat /work/mame.xml --out /work/groups.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer arcade-groups apply --plan /work/groups.json --out /work/groups-receipt.json --apply
```

Review the projected card counts, changes and held groups first. Finish the
ordinary metadata import and any selected library scan before applying a group
plan. Native identity changes since planning abort the transaction. For a repeat,
use the previous group plan as `--source-plan` and a new output path. The original
source batch can then be removed. `arcade-groups evidence` also retains compact
source identity evidence before deleting a large generated source plan.

Groups use the same source card or matching base descriptions within one DAT
`cloneof` family. Differently named clones can also join when two independent
metadata sources agree on their identity. A provider's reference to another
provider does not count as a second independent source. Across clone families,
the helper requires a matching base description, driver, exact year and
manufacturer (including bootleg variants), plus a shared real provider ID.
Unknown product names stay outside these additional inferences. Review the plan:
provider data can be wrong even when multiple sources repeat the same identity.
Dependencies, shared hardware and repeated titles alone never establish identity.
Competing source owners must all belong to the confirmed group. Conflicting
sequels, owner-specific IDs, locks and explicit exclusions remain held. If a
higher-priority provider assigns different source IDs to the versions, the
reviewed plan can clear those native identity fields in favor of a common real
provider. Their source evidence remains in the plan and in RomMeta.

This is a conservative grouping aid, not complete MAME semantic classification.
It cannot group a family with no suitable real provider identity. Unresolved
versions remain visible with reasons in the report. Category selection belongs
to library preparation, outside this command. It never hides or deletes games.

## Tests

From the source repository, with Python 3.10+, Pillow and PyYAML with LibYAML:

```shell
python -m unittest discover -s examples/romm-importer -p 'test_*.py'
go test ./internal/romm ./cmd/rom-meta
```

The tests exercise fake-native preservation, batch/no-op/partial failures, proof
rechecks, stale plans, image normalization/refresh and CHD observations. They do
not require credentials, a running RomM installation or access to a personal library.
