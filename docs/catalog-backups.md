# Retained backups

Successful merges and reviewed splits keep no backup by default. In the final
web review, check **Keep a backup of the affected platforms** to retain the
originals for that apply. This choice starts unchecked each time.

CLI opt-in:

```shell
rom-meta catalog fold --data-root /catalog --platform sega-cd --apply --keep-backup
rom-meta catalog split --data-root /catalog --review-plan split.json --apply --keep-backup
```

Without this option, temporary originals are removed after successful
activation and any requested history verification. If application or rollback
fails, the error reports any retained recovery files. Existing backups are
never automatically removed.

**Settings → Backups** lists retained platform and MAME backups, their logical
size, file count and folder modification time. **Delete…** asks for confirmation
and removes only that backup. Current library cards and shared hard-linked media
remain intact. Modification time is not necessarily the date of the merge;
logical size can exceed extra disk usage because media may be hard-linked.
Automatic expiry and restoration are not provided.

The same manager is available from CLI:

```shell
rom-meta catalog backups --data-root /catalog
rom-meta catalog backups --data-root /catalog --delete "Console.fold-backup-123"
# Review the entry, then confirm:
rom-meta catalog backups --data-root /catalog --delete "Console.fold-backup-123" --apply
```

The manager recognizes RomMeta platform/MAME directories directly under
`backups/`, including those created by earlier versions. It rejects symlinks,
changed revisions and deletion while a catalog writer is active. Other folders,
snapshots and incomplete temporary staging directories are outside this manager.
Do not delete recovery files from a failed operation until the catalog has been
checked.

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

Use the same option on dry runs. Cost reports show changed file lengths
(new, or old for deletions), new and reused recovery bytes, staged bytes,
elapsed time and estimated extra peak payload. The estimate takes the larger
of the initial copy and the final stage plus new recovery objects. It excludes
manifest overhead, indexes, intermediate repacks and filesystem allocation.
Hard links or compression can reduce actual usage. Keep a margin. A small edit
to a packed member may require saving a whole archive. Fetch can predict only
the initial stage before contacting providers.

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

Deleting a retained backup leaves history intact. Objects can outlive failed
or aborted attempts and may be shared across transactions. Use the explicit
[expiration preview](#history-storage-and-expiration) to inspect cleanup. Monitor free space, especially for large
media packs. The `stored_bytes` field counts newly stored recovery payloads
for one transaction. It does not measure total history size.

### Inspect and reverse a transaction

Open **Settings → Catalog history** on an editable server or use the CLI.
Filter by exact platform folder and part of a card folder. Both filters
ignore case. Check the time, origin, operation ID, affected cards, backup and
eligibility. A multi-platform operation has separate rows. Choose the
transaction ID for one platform. Filtering does not narrow the reversal.

```shell
rom-meta catalog history --data-root /catalog --platform Console --card Example
rom-meta catalog history show <id> --data-root /catalog
rom-meta catalog history diff <id> --data-root /catalog
rom-meta catalog history undo <id> --data-root /catalog
rom-meta catalog history undo <id> --data-root /catalog --apply --revision <preview-revision>
```

Replace angle-bracket placeholders before running. `show` lists changed
paths and `diff` shows recorded before and after hashes, directories,
absence and permission changes. The text preview shows the inverse direction. Each command
accepts `--json`. JSON file entries retain the original before and after
order, including in previews. Inspect `eligible`, `action` and any `hold`
before applying. A preview can exit successfully with `eligible: false`
and a reason. Only an eligible preview supplies a `revision`.

Ordinary transactions stage the documents needed to check references
and media in the operation's scope. A fold or split may need all media
of the selected cards. Undo and redo stage the recorded paths and check
dependencies against the current catalog. Unrelated media stays in place
even if hard links are unavailable. Explicit backups still require a
complete platform.

If a file publication stops, leave the private files in `.rommeta` in
place. Use the ID from the error or `catalog history`. The recovery command
also handles ordinary file transactions without retained undo history.

```shell
rom-meta catalog migrate --data-root /catalog --recover <id>
rom-meta catalog migrate --data-root /catalog --recover <id> --apply --revision <preview-revision>
```

Check the proposed action and revision first. Recovery continues a verified
sequence of renames or finalizes publication. It refuses conflicting files.
A temporary recovery log alone does not provide undo after success.

On Linux, ordinary v2 changes can leave unrelated card folders whose names
differ only by case in place. Both must be distinct existing directories
with unchanged documents. A change to either ambiguous name is blocked.

Schema migration has [separate requirements](catalog-v2.md#migrate-an-isolated-platform).
Older history records
check changed paths and all members of created or removed directories. New
records also check unchanged files and directories within affected cards.

Stop external writers before applying. Use `--revision` to require the
reviewed preview. Without it, `--apply` builds a fresh preview and confirms
that revision in one invocation. RomMeta rechecks the reversal under the
writer lock and stages from the current platform. Unrelated cards retain
their current contents. A changed input, occupied destination, broken
reference, damaged recovery data or dependent transaction can block the
whole unit. Review the reported paths and any newer transaction ID.
There is no force option or partial reversal within a transaction.

[Confirmed disc edits](catalog-v2.md#apply-confirmed-v2-disc-proposals)
also use version 4. Both sides are v2. Each reversal restores the recorded
card documents, including any changed fingerprint registers. Use the same
recovery procedure if publication stops mid-operation.

New schema migrations use local history manifest version 4. Undo and
redo check the platform's entire metadata inventory, including unchanged
card documents, headers and the storage marker. Added cards and unrelated
metadata edits can block reversal. Separate media and sidecars are outside
this check and remain in place. Undo restores the original v1 bytes,
including whole changed `metadata.zip` files. Redo restores the recorded
v2 bytes. Keep the history objects available until the rehearsal is complete.

On local Linux ZFS, RomMeta can synchronize a whole filesystem at two
boundaries for version 4. It flushes staged data and original documents
before recording the prepared transaction, then the replacements before
commit. The prepared record and pending marker still precede the first
replacement. Recovery flushes a previously published prefix too. If the
shared mount cannot be confirmed, individual file and directory flushes
remain in use. No dataset settings are changed.

Older migration records (manifest version 3) retain the original
whole-platform swap and recovery rules. Reversing them still requires
space for a full copy and checks media and other unchanged files.

An applied undo always records a new transaction. To redo, use the **new
undo ID**. To undo a redo, use the redo ID. Retrying an already reversed
transaction cannot apply it a second time.

```shell
rom-meta catalog history redo <undo-id> --data-root /catalog
rom-meta catalog history redo <undo-id> --data-root /catalog --apply --revision <preview-revision>
```

For ordinary reversals and legacy platform swaps, add `--keep-backup` to
an apply to retain the current platform separately. Version 4 reversals
reject this flag. Their journal stores the prior metadata documents.
If the command reports publication followed by a cleanup or index error,
inspect history before taking further action. A failed command can still
have published the new transaction.

### Inspect after a process crash

Stop catalog writers before interpreting the results. Run the following
commands against the catalog directory on disk, even when the API is offline.

```shell
rom-meta catalog history --data-root /catalog
rom-meta catalog history --data-root /catalog --json
```

Inspection is read-only. It takes no writer lock and lists transactions newest
first, with details and retained backup or staging paths when available.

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

CLI and web writers share `.rommeta/catalog-write.lock`. Preserve the journal
and any reported backup or staging directories. For a schema migration
or its undo or redo, follow [migration recovery](#recover-an-interrupted-migration)
below. For other operations, confirm the previous writer has stopped before
manually removing a stale lock.

On the next lock acquisition RomMeta checks manifests across the catalog and
reconciles ordinary prepared transactions. It marks a proven `unapplied` transaction
as `aborted` and a proven `published_unfinalized` transaction as `committed`.
This changes only the journal phase. An unreadable manifest or unresolved
prepared transaction blocks the shared writer lock, even with recording off.
Ordinary fold and split also verify committed recovery objects for their target
platform. A damaged object blocks those operations on affected platforms while
independent platforms can still proceed.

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

Crash detection relies on filesystem behavior, including the storage server
when using a network share. It cannot guarantee durability after power loss.

### Recover an interrupted migration

Stop writers and external readers. Use the same host and catalog root as
the interrupted migration, undo or redo. Preserve the journal, live
platform, staging files and any retained original. A pending migration
blocks ordinary writes. During version 4 publication, an exclusive access
lock and the persistent `.rommeta/migration-pending` marker guard normal
RomMeta reads. After a crash use the CLI to inspect history and recover
the catalog. Never remove the marker by hand.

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

A partial migration resumes in the original direction, including for undo
and redo. A second interruption requires a fresh recovery preview. A
missing pending marker after a partial replacement, unexpected document
bytes or changes out of order make the evidence uncertain. Preserve the
files for investigation. There is no force option. To reverse a completed
migration, use [history undo](#inspect-and-reverse-a-transaction).

An interrupted migration can leave a marked writer lock. On the same
host RomMeta can reclaim a matching marker after acquiring an exclusive
operating-system lock. It refuses an active, foreign or unverifiable lock.
Never delete `.rommeta/migration-guard`. Check for writers on every host
before investigating any stale lock manually.

## History storage and expiration

History has no automatic expiration or quota. Cleanup is permanent and covers
all platforms, regardless of filters in the history list. It leaves the live
catalog and independent backups untouched. In Settings, open **Catalog history**
and **Manage storage** to inspect usage, preview a cutoff and review affected
transaction IDs before confirming.

```sh
rom-meta catalog history usage --data-root /catalog --json
rom-meta catalog history expire --data-root /catalog --before 2026-01-01 --json
rom-meta catalog history expire --data-root /catalog --before 2026-01-01 --apply --revision <preview-revision>
```

A date means midnight UTC. An RFC3339 timestamp also works. Review the IDs,
object count and reclaimable bytes before passing the same cutoff and preview
revision to apply. Only eligible transactions created strictly before the
cutoff expire. Usage measures file lengths. `object_bytes` counts each stored
payload once, `logical_bytes` counts every retained reference, and
`deduplicated_bytes` measures the savings from sharing payloads. The report
separately counts audit manifests and unreferenced object bytes.

With `serve --edit`, use `GET /api/catalog/history-usage` for usage. Send
`POST /api/catalog/history-expire` with `Content-Type: application/json` and
`{"before":"2026-01-01"}` for a preview. Review `ids`, `protected`, `objects`
and `bytes`, then send the same request with the returned revision and both
confirmations, for example
`{"before":"2026-01-01","revision":"<preview-revision>","apply":true,"confirm":true}`.
The usual authentication and same-origin checks apply. A busy writer or
changed preview returns HTTP 409. Inspect history and preview again.

Expired transactions retain their audit records and lose undo and redo.
Retained and pending transactions protect their objects and the predecessors
they need. Cleanup stops on uncertain evidence. Old unreferenced objects
from failed writes or interrupted cleanup can also be reclaimed by their
file modification time. Expiration markers are written before object removal.
After an interruption, inspect history and generate a fresh preview to finish
cleanup. Never delete individual history files by hand.

## Binary media checks

History scans the first 8 KiB of each media file, including packed media.
A raw NUL byte separates fragments in this scan. This prevents unrelated
bytes in compressed images from forming a URL with embedded credentials.
Every fragment is checked, including URLs containing percent-encoded bytes.
Text placeholders also undergo the full text check.

## Provider text and migration history

Both preflight and journal preparation check the original and replacement
payloads. For a root card `game.yaml` up to 2 MiB, a potential credential
can receive a second structural check. Only specific phrases in known
LaunchBox, ScreenScraper, IGDB and OpenVGDB match fields qualify. They
include title forms such as `Top Secret: The Lost Castle`, narrative
constructions in English and French, directional button sequences, and
Italian and Portuguese descriptions of game password features. The
check accounts for each match in the decoded field and the raw document.
Keys, comments, notes, other documents and larger payloads retain the
strict filter. Ambiguous YAML or any additional credential signal blocks
the exception. Never disable history to work around a refusal.
