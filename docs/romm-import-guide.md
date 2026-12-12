# Import offline metadata into RomM

**Highly experimental:** RomM export has known issues. Results may be incomplete
or incorrect.

Use an importer image matching the server exactly (5.4.1, 5.5.1 or 5.5.2).
Regenerate plans after a version change. An administrator configures
native DB, library, Resources and catalog API access once; see
[setup](romm-server-importer.md).
A website login is insufficient. Your computer needs no Resources share.

## 1. Scan games in RomM

Scan your ROM folders in RomM first. The importer enriches those existing games,
not every catalog card. List native platform names/aliases in its environment:

```shell
python importer.py platforms
```

The physical RomM folder must match a catalog platform folder or an explicit
metadata alias. For a folder called `snes`, for example, a test platform can
declare `display_name: snes` in `_platform.yaml`. Check the matched and skipped
counts before applying. CLI selector aliases alone do not establish this binding.

## 2. Start rom-meta once for the whole metadata catalog

For a protected API, set the same `ROMMETA_API_TOKEN` (at least 32 characters)
in the private environment of both the server and importer. For an API without
authentication, leave it unset or empty; the importer sends no Authorization
header. Native DB/Redis/RomM credentials are configured separately. Then run:

```shell
rom-meta serve --data-root "<metadata catalog>" --profile "<export-romm-api.yaml>" --addr 0.0.0.0:8787
```

Use [the profile](../examples/export-romm-api.yaml) and an address reachable by
the importer. Leave this catalog-only service running across platforms; no
source-side system ROM folder is needed.

## 3. Prepare an import

All scanned platforms:

```shell
python importer.py plan --all --api http://<rom-meta-host>:8787 --out plan.json
```

One native name/alias:

```shell
python importer.py plan --platform "Sega Game Gear" --api http://<rom-meta-host>:8787 --out plan.json
```

An ordered selection (duplicate aliases for one platform fail):

```shell
python importer.py plan --platform "Sega Master System/Mark III" --platform "Game Boy" --platform "Game Boy Color" --platform "Sega Mega Drive/Genesis" --api http://<rom-meta-host>:8787 --out first-four.json
```

Systems run sequentially. IDs/paths and bounded `plan-parts` are generated;
keep parent, parts and receipts together. There is no collection ceiling;
`--limit 20` deliberately samples each supported platform. Review changes,
gaps/ambiguities and media space; hashing/selected media can take time.

For a matched regional release with a declared title, the importer uses that
title for an empty or scanner-generated RomM name. Equivalent provider
spelling and punctuation are retained. For example, the US, Japanese and
European versions of Contra III can each display their own title. Custom names
and name locks are respected on subsequent imports.

Provider IDs respect release scope. Ambiguous providers are omitted while other
metadata remains. Fingerprint sizes accept YAML integers or decimal strings;
invalid byte counts and transport/document/proof errors stop planning. Renamed
translations never inherit retail identity by title similarity.

Exact cartridge readers cover nine API families. CHD headers and complete catalog
release names extend metadata lookup to other files and installed folders,
including MAME sets, RVZ, WUX and other cartridge archives. These matches remain
**unverified**; no payload, set-version or emulator compatibility is inferred.
All available catalog systems participate in `--all`; absent source systems and
ambiguous/unknown names are reported. Native files and manual state are preserved.
See [catalog name observations](catalog-api.md#catalog-names-for-other-formats).

To narrow an optical selection:

```shell
python importer.py plan --platform "<optical-platform>" --match "<filename-fragment>" --api http://<rom-meta-host>:8787 --out optical-plan.json
```

Repeated `--match` means case-insensitive OR, before `--limit`. Use the same filters
with `check`, `cover-baseline` or `refresh`; exclusions are reported separately.
Native names/aliases must resolve to one catalog capability or planning stops.
See [optical evidence](catalog-api.md#chd-game-observations).

## 4. Check and import

After review:

```shell
python importer.py apply --plan plan.json
python importer.py apply --plan plan.json --apply --out result.json
```

First apply preflights without writes; `--apply` stages/verifies media and actual
input proofs, then imports generated parts. Fill-only preserves owner data,
covers and locks. Do not scan/edit selected games or mutate the source during
apply. Reload RomM and inspect game pages.

For prepared translations, the native card uses the original game's regional
heading. It omits mastering codes parsed from the authority name and preserves
meaningful subtitles, explicit custom names and name locks. Translation titles
and credits remain in derivative provenance. Other hacks keep their own title
unless their ancestry includes a translation.

In the plan, `providers.derivative.original_edition` describes the adjacent
`metadata_release`. A `declared-base` can show mastering codes for the explicitly
linked edition. A `metadata-default` labels the game's default as the metadata
source. The translation's pressing remains unknown in that case. The plan
reports this for each member of a CHD group. Stock RomM still uses filenames in
its edition selector. The plan retains the exact release keys.

Receipts record completed parts. After failure, fix the cause and create a fresh
plan with new filenames; completed imports remain. For a read-only repeat:

```shell
python importer.py check --all --api http://<rom-meta-host>:8787 --out check.json
```

Use the same platform/filter selection. Unchanged imports report zero changes/
media bytes. `check` compares metadata/stored references and exact ROM proofs,
without rereading Resources, so it is not a media-content/existence audit. Its
report cannot be applied. New writes need `plan` with full resource-baseline checks.

## 5. Add games or metadata later

Scan new games and repeat steps 3–4 with new output names. Normal CLI catalog/profile
changes refresh the API automatically; external catalog edits need a restart.
The same service handles all supported systems. Fixed-selection/native-ID commands
remain available for scoped advanced operations; they are not ordinary fill-only import.

## Correct grouping and refresh cover choices without reimporting other media

Upgrade API/importer together. Capture the baseline **before** changing cover policy:

```shell
python importer.py cover-baseline --platform "Sega Game Gear" --api http://<rom-meta-host>:8787 --out covers-before.json
```

Use the supplied region-first profile, then restart only rom-meta and prepare/apply:

```shell
python importer.py refresh --platform "Sega Game Gear" --api http://<rom-meta-host>:8787 --cover-baseline covers-before.json --out update.json
python importer.py apply --plan update.json --apply --out update-result.json
```

Use matching repeated platforms or `--all` on baseline/refresh. Review the quality
report: conflicts stay held; game-only matches remain unverified. Apply stages
files and checks the plan immediately before writes, rereading changed ROMs; a
separate dry run is optional.

A cover changes only if source choice differs and the current unlocked pair
matches the baseline. Old bytes remain; other artwork/video/manuals are not
reread/imported. No JSON authoring is needed. Repeat `refresh` with the same
baseline and new output name to confirm zero changes/media bytes.

For a previously imported shared title, the optional `imported_name` in a
reviewed `covers["<ROM ID>"]` baseline entry records the exact prior name.
Add it only with evidence from the earlier import. Keep the original file
and review a copy. The importer never infers this permission from an
existing name or cover path. With an unchanged cover baseline, a hash match
and an unlocked, unchanged shared name, the explicit edition title and the
selected title must agree. The name can then change even if the artwork
stays the same. Variants and name-only matches do not qualify.

`--reuse-plan previous-update.json` (also prior generated import/check/baseline)
reuses unchanged ID/name/size observations for a draft; new games are read normally.
Changed targets are always reread before writing, so reuse cannot create proof.
For CHD sets, refresh checks the file names and sizes recorded by RomM against
the observed files during planning and again before applying a saved plan.
A matching total size alone is insufficient.
Keep the previous parent/parts together.
