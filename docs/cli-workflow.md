# Operator workflow: import, enrich, fold, export

Examples use Game Gear; substitute your paths/platform. Keep catalog, source ROMs
and output separate. The normal workflow needs no server, local API token or
manual hash/review plan. Use `rom-meta help <command>` or `--help` for flags.

New platforms use [schema 2](catalog-v2.md#import-and-refresh-an-isolated-v2-platform).
Refresh keeps the platform's existing schema. For a new legacy platform,
pass `--schema 1` on both preview and apply. A conflicting explicit version
stops import. To convert an existing platform, follow the
[migration and rollback guide](upgrade-to-v2.md#migrate-one-platform).

## 1. Initialize and import a DAT

```shell
rom-meta init "<catalog>"
rom-meta dat plan "<platform.dat-or-zip>"
rom-meta dat import "<platform.dat-or-zip>" --data-root "<catalog>"
rom-meta dat import "<platform.dat-or-zip>" --data-root "<catalog>" --apply
```

`dat plan` identifies the dataset/platform and ZIP members. Use `--member` for
multi-DAT archives or `--platform` when detection needs a name. Logiqx XML from TOSEC retains its own authority; ClrMamePro text requires
conversion to XML first. Import previews
changes; `--apply` writes release/checksum records, preserving existing metadata/
media. It does not copy ROMs. Unresolved identities stop mutation with a report.

To make an ordinary DAT import reversible, add `--history` to both commands.
Recording is off by default. This works for a new platform and for a refresh.

```shell
rom-meta dat import "<platform.dat-or-zip>" --data-root "<catalog>" --history
rom-meta dat import "<platform.dat-or-zip>" --data-root "<catalog>" --history --apply
```

Review the changed bytes, new and reused recovery data, staging size, estimated
peak space and elapsed time. Apply reads the current inputs again. Save the
printed transaction ID for [history and undo](catalog-backups.md). Undoing
creation removes the platform only if the reviewed state is still safe to
reverse. Unchanged imports create no transaction. The initial classified MAME
snapshot import rejects `--history`.

Optical DAT import previews inferred disc sets with their exact slot keys and
review reasons. It applies clear additions alongside the release records.
The rule uses explicit Disc/Disk numbers in original authority names and checks
all known releases on the card after reconciliation. Two or more contiguous
slots can form a set without a stated total. If a total is stated, every member
must agree and the sequence must fill it. A name-based declaration describes
catalog membership. Dump verification and installation status remain separate.

Each edition retains all non-number qualifiers, including region, revision,
mastering and content labels. The planner holds gaps, conflicting declarations,
ambiguous numbering, uncertain roles and candidates split across cards. It
preserves saved sets and reports discrepancies when the incoming DAT omits known
members. Review items for disc sets allow independent additions to proceed.

On v1, backfill uses the same planner and existing release authority names. Redump
platforms and platforms with `rom_layout: optical` are eligible. When the
platform has no authority header, backfill can use explicit Redump release
authority. Arcade dependencies and ordinary cartridge DATs are outside this
scope. Omit `--platform` to visit the library one platform at a time.

```shell
rom-meta dat disc-sets --data-root "<catalog>" --platform "<optical platform>"
rom-meta dat disc-sets --data-root "<catalog>" --apply
```

For reversible backfill, add `--history` to `dat disc-sets` on preview and
apply. Use the same platform selection on both runs. Each changed platform
gets its own transaction ID. If a later platform fails, earlier transactions
remain available for review and undo. Sets inferred during DAT import belong
to that import's transaction.

For the browser alternative, run `rom-meta serve --data-root "<catalog>" --edit`
after initialization. **Import DAT** uploads the file, prepares the same import
plan and applies it after review. **Operations** reconnects to current progress
after closing/reopening the browser while the server stays running. See
[the browser workflow](catalog-editing.md#import-into-a-new-library).
The CLI commands above remain a complete standalone path.

## 2. Enrich metadata, then inspect coverage

```shell
rom-meta sources list --data-root "<catalog>"
rom-meta fetch --data-root "<catalog>" --platform gamegear --source launchbox --type metadata --limit 10
rom-meta fetch --data-root "<catalog>" --platform gamegear --source launchbox --type metadata --limit 10 --apply
rom-meta sources coverage --data-root "<catalog>" --platform gamegear
```

LaunchBox needs no account. First fetch may download its snapshot; `--limit`
limits cards, not snapshot bytes. Configured snapshots are reused. Preview may
query/download/cache source data but does not write provider stanzas. Review
match/not-found counts before apply; repeats skip saved work.

Remove `--limit` to continue. Omit `--source` for configured applicability/order;
configure credentials for providers that need them. Use `--type artwork` or
`--type video` for media. Missing matches remain gaps, not guessed identities or
reasons for bulk overwrite.

For [reversible fetch](fetch.md#reversible-fetch), add `--history` to both
commands and specify one exact platform directory. Its preview runs offline
and estimates staging space. Each changed provider task creates one history
entry on apply. Quota use, caches and reports stay outside undo.

## 3. Fold duplicate regional cards with explicit review

```shell
rom-meta catalog fold --data-root "<catalog>" --platform gamegear --details
rom-meta catalog fold --data-root "<catalog>" --platform gamegear --interactive
```

Preview shows candidates, evidence, retained card and held conflicts. Interactive
choices: `yes` merges; `no` saves rejection of that evidence; `skip`/Enter defers;
`quit` stops. Writes print backup/recovery paths. No candidates is valid: DAT
import may already group the releases. `--apply` is a separate automatic bulk path
that still respects held conflicts. Distinct products must remain separate.

Add `--history` to a non-interactive `catalog fold` or `catalog split`
preview to estimate recovery data and peak space for each staged platform.
Include it again with `--apply` to record the changes. A split preview with
`--details` includes these figures under `history_cost`. Interactive fold
records the choices you accept when `--history` is set.

Partitions, release reassignment and explicit primaries use advanced reviewed
JSON plans. They are not required for ordinary whole-group fold. Source aliases
alone do not justify an incorrect match.

## 4. Export and enrich a frontend

```shell
rom-meta validate "<catalog>"
rom-meta export --target es-de --platform gamegear --data-root "<catalog>" --rom-root "<one-system-ROM-directory>" --destination "<ES-DE-data-directory>"
rom-meta export --target es-de --platform gamegear --data-root "<catalog>" --rom-root "<one-system-ROM-directory>" --destination "<ES-DE-data-directory>" --apply
```

Export is offline and reports exact/name matches, ambiguity, unsupported inputs and
text/media coverage. Preview creates no native output or media downloads. Apply
adds games and fills missing metadata/media with backups, preserving native user
fields and source ROMs. The same command supports `--target launchbox`. Use
`--out <new-directory>` instead when a portable package is needed. See the
[shared frontend interface](frontend-export.md).
`--profile` is optional; use a reusable profile for language/source/media priorities.
For an ES-DE root containing system subfolders use `--all` or `--platforms` instead
of `--platform`. Reader support and game-only evidence remain explicit limits.
For a catalog on another machine, replace `--data-root` with `--api <origin>`;
run the same `serve` there and keep ROMs on the client. See the
[network walkthrough](offline-export.md#export-from-a-remote-catalog).

## Optional: inspect the result through HTTP

```shell
rom-meta serve --data-root "<catalog>"
```

One address serves the browser, `/api/*`, `/v1/*`, `/docs` and `/openapi.json`.
No profile or token is required. Default bind is `127.0.0.1:8787`. Add `--edit`
to correct cards and review automatic fold plans in the browser; see the
[browser editor guide](catalog-editing.md). Run catalog preparation, browser writes
and consumer imports sequentially. See [catalog API](catalog-api.md) for optional
access protection and consumer setup, and [offline export](offline-export.md) for
consumers.

The [operator regression](https://github.com/divanikus/rom-meta/blob/main/cmd/rom-meta/operator_workflow_test.go) tests this
loop offline with synthetic DAT/provider data, including resume and preservation.
