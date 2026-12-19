# Operator workflow: import, enrich, fold, export

Replace the Game Gear example with your platform. Keep catalog, ROM and
output paths separate. Review each preview before applying. Run only one
catalog writer at a time. See the [browser alternative](web-walkthrough.md).

## 1. Initialize and import a DAT

```shell
rom-meta init "<catalog>"
rom-meta dat plan "<platform.dat-or-zip>"
rom-meta dat import "<platform.dat-or-zip>" --data-root "<catalog>"
rom-meta dat import "<platform.dat-or-zip>" --data-root "<catalog>" --apply
```

`dat plan` detects the dataset and ZIP members. Use `--member` or
`--platform` to resolve ambiguity. Convert ClrMamePro text to XML first.

New platforms use v2. To create a v1 platform, add `--schema 1` to both
commands. Refresh preserves the schema. Use the [migration guide](upgrade-to-v2.md)
to upgrade. For [local undo](catalog-backups.md#local-history) add
`--history` to preview and apply on supported workflows.

Review optical disc counts and unresolved groups. For existing v1
Redump or optical catalogs, preview backfill on one platform.

```shell
rom-meta dat disc-sets --data-root "<catalog>" --platform "<optical platform>"
rom-meta dat disc-sets --data-root "<catalog>" --platform "<optical platform>" --apply
```

## 2. Enrich metadata, then inspect coverage

```shell
rom-meta sources list --data-root "<catalog>"
rom-meta fetch --data-root "<catalog>" --platform gamegear --source launchbox --type metadata --limit 10
rom-meta fetch --data-root "<catalog>" --platform gamegear --source launchbox --type metadata --limit 10 --apply
rom-meta sources coverage --data-root "<catalog>" --platform gamegear
```

[Configure providers](source-setup.md) first. LaunchBox requires no account.
`--limit` limits cards, not the initial snapshot download. Remove it to
continue. Omit `--source` to use configured priorities. Fetch artwork and
video after metadata. See [reversible fetch](fetch.md#reversible-fetch).

## 3. Fold duplicate regional cards with explicit review

```shell
rom-meta catalog fold --data-root "<catalog>" --platform gamegear --details
rom-meta catalog fold --data-root "<catalog>" --platform gamegear --interactive
```

Inspect the retained card and conflicts. Choose `yes` to merge, `no` to
record rejection, `skip` or Enter to defer, `quit` to stop. `--apply`
runs automatic groups separately. Use [reviewed plans](reviewed-fold-plans.md)
for partial groups or release reassignment.

## 4. Export and enrich a frontend

```shell
rom-meta validate "<catalog>"
rom-meta export --target es-de --platform gamegear --data-root "<catalog>" --rom-root "<one-system-ROM-directory>" --destination "<ES-DE-data-directory>"
rom-meta export --target es-de --platform gamegear --data-root "<catalog>" --rom-root "<one-system-ROM-directory>" --destination "<ES-DE-data-directory>" --apply
```

Check matches and destination changes before the second command.
Close the frontend and back up your installation. See [LaunchBox,
remote catalogs and packages](frontend-export.md).

## Optional: inspect the result through HTTP

```shell
rom-meta serve --data-root "<catalog>"
```

Open http://127.0.0.1:8787 or [configure API access](catalog-api.md).
Add `--edit` only for writes.
