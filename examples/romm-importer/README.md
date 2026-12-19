# RomM server importer example

**Highly experimental.** This one-shot job enriches scanned games via
native RomM handlers and the RomMeta API. It needs administrator access.
Use the [operator guide](../../docs/romm-import-guide.md) for routine imports.

## Files and requirements

- Use matching RomMeta CLI, server and importer revisions. Match the job
  image to RomM **5.4.1, 5.5.1 or 5.5.2**. A heartbeat mismatch stops
  the job before database access. Regenerate plans and baselines after upgrades.
- Provide DB and Redis access, read-only config and ROMs, writable Resources
  and work directories. Use the native UID/GID. Check ownership before
  enabling writes. Keep secrets and generated files outside Git.

## 1. Build the job image

Build the Linux CLI from the repository root, then choose **one**
Docker build command. Windows users can place the extracted Linux binary
at `bin/linux-amd64/rom-meta`. The first image defaults to 5.4.1.

```shell
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/linux-amd64/rom-meta ./cmd/rom-meta
docker build -f examples/romm-importer/Dockerfile -t rommeta-romm-importer:local .
```

For a 5.5.2 server, use the matching image.

```shell
docker build --build-arg ROMM_IMAGE=ghcr.io/rommapp/romm:5.5.2@sha256:2a25d29b01e74189b6d64565a9a71ca4c5bd578a2acf45abdc13477599da7076 -f examples/romm-importer/Dockerfile -t rommeta-romm-importer:local .
```

For 5.5.1 use the following build.

```shell
docker build --build-arg ROMM_IMAGE=ghcr.io/rommapp/romm:5.5.1@sha256:9cf791699654b73f94de5bb4d2433561023f2038738e9b484fe531a54980264b -f examples/romm-importer/Dockerfile -t rommeta-romm-importer:local .
```

## 2. Configure the server job

In a separate deployment directory, copy the Compose/env examples to `compose.yaml`
and `deployment.env`. Set native config/ROM/Resources/work paths, network and
UID/GID; make work writable by that user. This defines only the importer job.

Create `private/romm.env` with the installation's actual values.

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

Use actual database and Redis ports. `ROMM_SERVER_URL` must reach the native
heartbeat. Put only the shared `ROMMETA_API_TOKEN` (at least 32 characters)
in `private/api.env`, or create an empty file for an unprotected API.
Restrict file permissions. Compose needs `env_file` with `format: raw`.
Use raw values without quotes or comments. Validate without printing secrets.

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools config --quiet
```

For reviewed cross-title exclusions, set
`ROMM_HASHEOUS_EXCLUSIONS={"Exact native platform folder":[12345]}`
in `private/romm.env`. Check `excluded_identity_slots` in a new plan.
Existing assignments need separate repair. Older servers can require
the legacy `ROMM_PROVIDER_OWNERSHIP` file.

## 3. Start the catalog API

Run matching `serve` separately, with a token only when protection is enabled. Containerized
catalog and profile mounts can stay read-only.

```shell
rom-meta serve --data-root /catalog --profile /config/export-romm-api.yaml --addr 0.0.0.0:8787
```

Use [the profile](../export-romm-api.yaml) and a network reachable by the job
(`rommeta-api` below); use HTTPS across trust boundaries. Catalog mode needs no
ROM mount or per-platform restart. Normal CLI changes refresh automatically;
restart after external catalog edits. See [API limits](../../docs/catalog-api.md).

## 4. Plan, review, apply and repeat

Run each command separately from the deployment directory.
Review the plan and the read-only preflight before using `--apply`.

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer platforms
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer plan --platform 'Sega Game Gear' --api http://rommeta-api:8787 --out /work/plan.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer apply --plan /work/plan.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer apply --plan /work/plan.json --apply --out /work/result.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer check --platform 'Sega Game Gear' --api http://rommeta-api:8787 --out /work/check.json
```

Do not scan or edit selected games or change the catalog during apply.
Writes commit sequentially. After partial success, use receipts to assess
scope and generate a fresh plan. Never replay stale parts. `check` does
not audit media bytes. See [batch and refresh](../../docs/romm-import-guide.md).

## Native v2 editions and RomM gallery grouping

The v1 API carries [v2 cards](../../docs/catalog-v2.md). Check `edition`,
`release`, `metadata_release` and `variant`. `edition_grouping_risks`
predicts groups for selected rows only. User filters and unselected rows
can change the live result.

- [RomM 5.4.1](https://github.com/rommapp/romm/blob/5.4.1/backend/handler/database/roms_handler.py)
  partitions a platform by its first populated identifier in IGDB,
  ScreenScraper, MobyGames, RetroAchievements, Hasheous, LaunchBox,
  TheGamesDB, Flashpoint and Steam order, falling back to the ROM ID.
- [RomM 5.5.1](https://github.com/rommapp/romm/blob/5.5.1/backend/utils/sibling_groups.py)
  and 5.5.2 join versions transitively through shared identities. Two editions with
  distinct IGDB IDs can still group through a shared ScreenScraper ID.
  The [database handler](https://github.com/rommapp/romm/blob/5.5.1/backend/handler/database/roms_handler.py)
  recomputes affected groups when identity fields change.

Ownership checks include the whole lookup scope. A direct claim shared
across cards needs matching card sets from two of IGDB, ScreenScraper
and LaunchBox. Indirect claims cannot corroborate themselves. Keep
competing IDs in provenance. Never invent IDs to control grouping.

## Prepared translations and other variants

`providers.derivative` records the translation or hack, credits and
evidence. Translations use the regional original heading. Only a
`declared-base` can identify a pressing. `metadata-default` supplies
display values only. Original provider IDs and verification flags
cannot prove the modified file's identity.

For numbered CHDs every member needs a declared variant of the same
game. `disc_variants` preserves individual credits and bases. The first
member supplies metadata. A name or combined-header match requires
`game_binding: true` and cannot verify payload integrity.

## Mapping and limits

- [Input coverage](../../docs/export-scenarios.md#romm-example-coverage)
  distinguishes cartridge hashes, complete names and CHD headers.
- Normal import fills gaps, respecting existing media, locks and owner
  fields. Use [cover refresh](../../docs/cover-refresh.md) or
  [identity repair](../../docs/igdb-links.md) for reviewed replacements.
- Select media only from the variant chain, release, edition and shared
  folders. A unique donor in the same edition may supply a specifically
  selected cover. Other files in its folder stay excluded.
- Budget room for staging and derivatives. Source files stay intact.
  Keep receipts and original bytes for scoped recovery.

## MAME version groups without reimporting media

**5.4.1 only.** Finish scanning and importing first. Use the full
platform plan and the matching official listxml DAT. Review proposed
changes and held groups before running the second command.

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer arcade-groups plan --platform 'Arcade' --api http://rommeta-api:8787 --source-plan /work/plan.json --dat /work/mame.xml --out /work/groups.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer arcade-groups apply --plan /work/groups.json --out /work/groups-receipt.json --apply
```

Grouping can change identity fields and fill an absent IGDB slug.
It can **clear differing higher-priority IDs** in favor of a common real
provider. Changes since planning abort the transaction. Locks, competing
owners and conflicting sequels remain held.

Check clone relationships, base descriptions and direct provider evidence.
Across families, require matching base description, driver, year,
manufacturer and a shared real ID. Hardware alone is insufficient.
Repeat with the previous group plan as `--source-plan` and a fresh output.
Preserve compact evidence with `arcade-groups evidence` before removing
a large source plan.

## Tests

Run from the source repository with Python 3.10+, Pillow and PyYAML with LibYAML.

```shell
python -m unittest discover -s examples/romm-importer -p 'test_*.py'
go test ./internal/romm ./cmd/rom-meta
```

Tests use synthetic data. They cannot establish live server compatibility.
