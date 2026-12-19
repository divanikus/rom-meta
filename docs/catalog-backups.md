# Retained backups

| Need | Use |
| --- | --- |
| Keep the original platform after a merge or split | **Keep a backup** or `--keep-backup` |
| Reverse recorded changes | [Local history](#local-history) |
| Resume a failed write | [Crash inspection](#inspect-after-a-process-crash) |

Backups are off by default. Keep independent copies for manual edits
and failures affecting the catalog disk.

```shell
rom-meta catalog fold --data-root /catalog --platform sega-cd --apply --keep-backup
rom-meta catalog split --data-root /catalog --review-plan split.json --apply --keep-backup
```

Review retained copies under **Settings → Backups** or with the CLI.
Logical size can exceed disk use when files share hard links. Deletion
removes the selected backup only. Replace the sample name before running.

```shell
rom-meta catalog backups --data-root /catalog
rom-meta catalog backups --data-root /catalog --delete "Console.fold-backup-123"
# Review the entry, then confirm:
rom-meta catalog backups --data-root /catalog --delete "Console.fold-backup-123" --apply
```

Only recognized platform and MAME directories under `backups/` qualify.
The manager rejects symlinks, active writers and changed revisions.
Preserve incomplete recovery files. There is no automatic restore.

## Local history

Migration, undo and redo always record history. For other workflows,
enable history in the browser before reviewing a change, or add `--history`
to a supported command. Each changed platform or provider task gets a
transaction ID. Fold platforms from one apply share an operation ID.
Earlier successful transactions survive later failures.
Previews and unchanged results create no entries. On fold or split, use
`--keep-backup` independently to retain the original platform directory.

| Workflow | Recorded unit and limits |
| --- | --- |
| [Schema migration](catalog-v2.md#migrate-an-isolated-platform) | One complete trial platform from v1 to v2, including headers and changed metadata packs. Recording is mandatory. |
| Browser card editor | One save, including structured edits, raw YAML, fingerprints and disc-set declarations |
| Fold and reviewed split | One platform including keep-separate choices. Recorded Arcade folds include the accepted MAME binding file and selected ordinary and native groups together. |
| Ordinary DAT import, refresh or `dat disc-sets` backfill | One platform including inferred disc sets. Undo of platform creation checks every member and refuses to remove later additions. Initial MAME snapshot import is unsupported. |
| [Variant staging](prepare-variants.md#optional-local-history) | One new output platform at a time. Source files, policy and staging receipts remain separate. |
| [Fetch](fetch.md#reversible-fetch) | One metadata, artwork or video task on one exact platform. Provider requests, quota, caches, reports and credentials stay outside undo. |

```shell
rom-meta catalog fold --data-root /catalog --platform sega-cd --history
rom-meta catalog fold --data-root /catalog --platform sega-cd --apply --history
rom-meta catalog split --data-root /catalog --review-plan split.json --apply --history
```

Use the same history option for preview and apply. Check `peak_bytes`
and leave room for filesystem overhead, indexes and repacking. A changed
member may require a whole archive. Fetch estimates only initial staging.

History covers writes through the listed operations with recording enabled.
It excludes direct edits on disk, one-off repair tools, storage conversion,
IGDB maintenance, external download plans, multi-platform fetch, exports
and changes made in RomM. Derived indexes can be rebuilt. Catalog settings,
source archives and private runtime state remain outside the journal.
Keep all writers on a compatible version before using new transaction kinds.

RomMeta stores private manifests and recovery objects in `.rommeta/history/`
under the catalog root. Share the portable catalog files separately. Manifests
describe actions, paths and before/after fingerprints. RomMeta keeps independent
copies of prior bytes needed for recovery, including whole changed archives,
and deduplicates them by SHA-256. Recording supports card YAML, notes, catalog
media and their supported packs. Unsupported payloads, unsafe archives, links
or suspected secrets can block the write. These checks cannot detect every
secret. Protect the history directory like the original catalog.

Backups and history are independent. See [expiration](#history-storage-and-expiration)
to reclaim history space.

### Inspect and reverse a transaction

Open **Settings → Catalog history → Details** or use the CLI.
Replace placeholders with the transaction ID and the revision returned
by its own preview.

```shell
rom-meta catalog history --data-root /catalog --platform Console --card Example
rom-meta catalog history show <id> --data-root /catalog
rom-meta catalog history diff <id> --data-root /catalog
rom-meta catalog history undo <id> --data-root /catalog
rom-meta catalog history undo <id> --data-root /catalog --apply --revision <preview-revision>
```

Check `eligible`, `action` and `hold` even after a successful preview.
`--json` retains the original before/after order. Stop other writers.
Use `--revision` to bind the reviewed operation. Changed paths, dependencies
or missing recovery data can block the whole reversal.

**Redo takes the new ID returned by undo.** Undoing a redo takes the redo ID.

```shell
rom-meta catalog history redo <undo-id> --data-root /catalog
rom-meta catalog history redo <undo-id> --data-root /catalog --apply --revision <preview-revision>
```

| Transaction | Reversal scope |
| --- | --- |
| Ordinary edit | Recorded paths and current dependencies. Folds and splits may need all media on selected cards. Unrelated media stays in place. |
| Schema migration (manifest v4) | Checks all platform metadata, including headers and storage marker. Added cards can block reversal. Restores document bytes and changed archives in place. |
| Disc edit (v4) | Restores affected v2 documents, including fingerprint registers. |
| Legacy migration (v3) | Checks and copies the whole platform, including media. |

`--keep-backup` works on ordinary reversals and legacy platform swaps.
Version 4 rejects it. A cleanup or index error can follow a committed
write. Inspect history before retrying.

### Inspect after a process crash

Stop catalog writers before interpreting the results. Run the following
commands against the catalog directory on disk, even when the API is offline.

```shell
rom-meta catalog history --data-root /catalog
rom-meta catalog history --data-root /catalog --json
```

| State | Meaning |
| --- | --- |
| `committed` | Publication was verified and recorded. |
| `cleanup_pending` | A verified temporary original or a resolved migration stage still needs cleanup. |
| `aborted` | The operation was cancelled before publication or the original was restored. |
| `unapplied` | The live platform matches the prior state and no moved original remains. |
| `partially_published` | A verified initial sequence of metadata replacements is live. Remaining documents are still staged. |
| `published_unfinalized` | All changes are live and verified. The journal still needs finalization. |
| `recovery_required` | The live platform is missing and the verified original remains. |
| `expired` | Deliberate retention cleanup removed undo eligibility. The manifest remains visible. |
| `uncertain` | Evidence conflicts, a manifest cannot be read or a recovery object is damaged. Inspect `detail`. |

Preserve `.rommeta/`, reported originals and staging files. On lock
acquisition RomMeta can reconcile proven ordinary transactions. Unresolved
manifests block writers even with recording off. Never remove an active
or unverified lock.

For a missing platform after an ordinary operation, preserve the reported
original and stage. With all writers stopped, verify the original against
the recorded before hashes and restore it only into an empty destination.
For MAME, compare the recorded
`bindings/romsets/mame/<snapshot>/catalog.yaml` hash as well. A failure to
publish the binding triggers platform rollback. An interruption between
the two replacements can leave mixed evidence and block writers. Preserve
both sides, inspect the journal and recover the matching platform and
binding together from verified originals before rechecking. A retained
Arcade backup includes the original binding under its relative path.
Never publish the binding as a game folder or guess which side won.

### Recover an interrupted migration

Stop writers and direct readers on all hosts. Use the same host and
catalog root. Never remove `.rommeta/migration-pending` or
`.rommeta/migration-guard` by hand. The same recovery command handles
interrupted undo, redo and ordinary file transactions without retained history.

```shell
rom-meta catalog history --data-root ./trial --json
rom-meta catalog migrate --data-root ./trial --recover <id> --json
rom-meta catalog migrate --data-root ./trial --recover <id> --apply --revision <recovery-revision>
```

Choose the transaction `id` from history. Recovery reads the platform from
that record. Omit `--platform`, `--review` and all disc flags. Inspect the read-only preview
and confirm only its proposed action using the **recovery** revision.

| State before recovery | Action |
| --- | --- |
| `unapplied` | `abort` keeps the original live platform and cancels publication. |
| `partially_published` | `resume` verifies the published and staged files and completes the remaining replacements in order. |
| `recovery_required` | `restore` returns the verified original to the missing live path of a legacy platform swap. |
| `published_unfinalized` | `finalize` records the verified publication. |
| `cleanup_pending` | `cleanup` retries index refresh after commit and removes verified temporary files after commit or abort. |

Resumption follows the original direction. After another interruption
preview again. Conflicting bytes, a missing marker or out-of-order changes
require investigation. There is no force option. A temporary recovery
record alone cannot reverse a completed operation.

## History storage and expiration

History has no automatic quota or expiry. Preview in **Settings → Catalog
history** or use the CLI. Expiration retains the audit record but
**permanently removes undo and redo** for the selected transactions.

```sh
rom-meta catalog history usage --data-root /catalog --json
rom-meta catalog history expire --data-root /catalog --before 2026-01-01 --json
rom-meta catalog history expire --data-root /catalog --before 2026-01-01 --apply --revision <preview-revision>
```

Use midnight UTC dates or RFC3339 timestamps. Review entries strictly
before the cutoff and the reclaimable bytes. Shared objects count once.
Pending transactions and required predecessors stay protected. After an
interruption, inspect history and generate a new preview.

With `serve --edit`, use `GET /api/catalog/history-usage` for usage. Send
`POST /api/catalog/history-expire` with `Content-Type: application/json` and
`{"before":"2026-01-01"}` for a preview. Review `ids`, `protected`, `objects`
and `bytes`, then send the same request with the returned revision and both
confirmations, for example
`{"before":"2026-01-01","revision":"<preview-revision>","apply":true,"confirm":true}`.
The usual authentication and same-origin checks apply. A busy writer or
changed preview returns HTTP 409. Inspect history and preview again.

## Binary media checks

History scans the first 8 KiB of each media file, including packed files.
NUL bytes separate fragments. Text placeholders receive a full text check.

## Provider text and migration history

Preflight and recording check both versions. Known provider fields in a
root `game.yaml` up to 2 MiB may qualify for a second check of common game
phrases. Keys, comments, notes and ambiguous input stay subject to the
strict filter. Never disable history to bypass a refusal.
