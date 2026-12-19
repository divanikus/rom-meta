# Manage your library in the browser

[Illustrated walkthrough](web-walkthrough.md) · [Edit cards](#correct-a-card) · [Merge](#let-fold-prepare-the-work) · [Export](#export-on-the-server-machine)

```shell
rom-meta serve --data-root /catalog --edit
```

Omit `--edit` for read-only access. Fixed selections are read-only.
Use a writable catalog mount. On Linux, run as the catalog owner to preserve
packed file ownership. Configure [access protection](catalog-api.md#optional-access-protection)
before allowing remote writes.

## Import into a new library

1. For a new library run `rom-meta init /catalog` before starting the server.
2. Choose **Import your first DAT** or **+** beside **Platforms**.
   Upload XML or a ZIP and choose the DAT member. Use the CLI for [MAME](arcade-import.md).
3. Review the platform, schema, counts and **Disc sets**. New platforms use
   v2. Refresh keeps the existing format. To enable undo, select **Record
   changes in local history** and **Prepare plan**.
4. Choose **Import into library**, then **Open platform** or **Fetch metadata**.
   A changed upload or destination requires a new plan.

Keep the tab open during upload. Limits are 256 MiB per upload, 512 MiB
per expanded XML member and 32 operations/uploads. ROMs stay on disk.

## Fetch metadata

1. Select platforms, then **Fetch metadata**. Choose providers, data types
   and optionally 1–32 workers. Provider limits still apply. Fix missing
   identities in **Settings → Platform mappings**.
2. **Review tasks** checks the plan offline. For [reversible fetch](fetch.md#reversible-fetch)
   choose one platform and enable history. Each changed task gets a transaction.
3. Choose **Start fetching** or **Enqueue**. Metadata runs before media.
   Monitor **Operations**. Totals can grow as files are discovered.
4. Use **Retry this stage** or **Prepare another pass**. Completed work
   survives failures. Changed provider settings need a new review.
   For limits and forced refresh, see [CLI fetch](fetch.md).

## Export on the server machine

Open **Operations → Add job → Export**. Paths belong to the server.
Mount ROMs read-only and the destination writable. Use the
[CLI](frontend-export.md) for remote catalogs and portable packages.

1. Choose an ES-DE data folder or LaunchBox installation. Select a single
   platform's ROM directory or the parent of multiple platform folders.
2. Set title, language, region, sources and media in **Selection profile**.
   **Load YAML** accepts up to 1 MiB. **Preview in new tab** shows the
   current catalog selection. Select edition and release together for
   repeated keys. [Save a profile or destination](frontend-export.md#saved-profiles-and-destinations)
   to reuse it.
3. **Prepare export plan** checks the actual ROMs and destination.
   Inspect conflicts, skipped systems and **Inputs needing attention**.
   **Download full plan** lists files and changes.
4. Exclude inputs or use **Choose game** to select a release or **Game only**.
   **Accept all with one candidate** stages unique name suggestions across
   pages. These choices do not verify a dump or a translation. Unsupported
   inputs still need a working reader.
5. **Update export plan** recalculates output without writing. Choices
   last for this operation. Excluding all inputs produces an empty plan.
6. Close the frontend and choose **Apply export**. Changed inputs require
   a fresh plan. After a partial write, replan against the current destination.
   There is no automatic backup or rollback.

One single-platform export can overlap a fetch for unrelated platforms.
Aliases and related DAT datasets count as the same platform.

## Edit library settings

**Save changes** writes one section of the CLI configuration. **Discard
changes** restores the draft's starting values. **Reload saved** rereads disk.
A stale revision or active writer blocks saving and keeps the draft.

| Section | Controls |
| --- | --- |
| Source priorities | Default metadata, artwork and video ranking |
| Enrichment | Acquisition order and worker count |
| Source connections | Provider endpoints, snapshots, limits and tools |
| Folding & regions | Preferred regions, groups and platform overrides for new plans |
| Platform names & mappings | Aliases and provider IDs |
| Media policies | Attribution and reuse rules |

The browser shows credential availability only. Change credentials through
[source setup](source-setup.md).

## Correct a card

Choose **Edit card**. Pick a source and, if needed, an **Entry**. Add or
remove translations one language at a time. **Other fields** exposes IDs
and structured values.

Switching tabs checks changed drafts without saving. **Done** validates
and writes all edits. **Discard** cancels them. Invalid or stale saves
keep the draft open. Reloading loses unsaved edits.

### Named manual variants

**+ My variant** creates a named metadata source. Its name is saved
immediately. **Done** saves only the fields you enter. **Rename variant**
keeps its ID. Enable new sources in **Settings → Source priorities** or
an export profile.

Use **new release record** to override a game-wide value for one release.
A scoped manual description stays with that release. Missing fields fall
through to other enabled sources. Use the same ID in `priority.metadata` in `config/sources.yaml` or in a profile.

<details>
<summary>Manual source example for a legacy card</summary>

```yaml
# config/curation.yaml
schema_version: 1
sources:
  manual.0123456789abcdef01234567:
    name: Short descriptions
```

```yaml
# Inside a card's game.yaml
sources:
  manual.0123456789abcdef01234567:
    matches:
      - descriptions:
          en: A short description for this collection.
      - release: Example (Japan)
        publisher: Regional publisher
```

</details>

### Provider records and existing library fields

Editing a provider changes its stored fields. Refresh may replace them.
**Source details** edits the surrounding record. For lasting corrections,
use a named source or **Card fields**. Clear an override to restore source
selection.

The library title identifies the card. Regional titles follow profile
priorities, then the edition-local title. LaunchBox uses the primary
version's title for the parent game.

### Edit Raw YAML

**Raw** includes the form draft. **Validate YAML** checks links and types
without saving. Use one mapping, unique keys, explicit values and existing
manual source IDs. Unknown fields and comments survive. A raw-only save
preserves the submitted text.

### Edit releases and fingerprints

Open **Edit card → Releases & fingerprints**. These edits register file
identities without modifying ROMs.

#### Native cards (schema 2)

1. Enter a key and choose **Add edition**. Set a display title if needed.
   Add a release or use the **Edition** selector on an existing release to
   move it. **Release key** renames a release within its edition. Each
   edition needs at least one release. Select the default edition and the
   default release for each edition when the choice is ambiguous.
2. For multi-disc releases, create each physical image once with **Add disc**.
   Expand an existing fingerprint and change **File owner** to its disc, or
   use **Add file** on the disc. A filename alone is an unverified hint.
3. Choose **Create disc set** on a release with no direct files. Select the
   preferred disc for each slot. A single slot is valid. Add alternatives
   for other pressings, or enter a companion card folder and its disc key.
   Order slots starting at 0 or 1. At least one slot must be required.
   Only a required slot can be the boot disc. Moving a slot keeps its
   boot selection, label, role and alternatives together.

Use **Validate changes** before saving. Moving a release updates exact
file, provider and variant references. A provider match spanning moved
and unmoved releases blocks the move. Check external profiles separately.

Only empty editions without dependencies can be removed. Deleting a set
keeps its discs. Referenced discs cannot be deleted. Edition and disc keys
stay fixed in this form. See [v2 ownership](catalog-v2.md#interpretation).

#### Legacy cards (schema 1)

**Add release** creates a draft. **Add file** records name, byte size,
hashes and the owner. Renaming a release updates local references but
leaves provenance and media paths intact. Before removing a release,
reassign or remove dependent records. **Undo removal** restores the draft.

#### Saving a draft

Both document revisions are checked, including a missing fingerprint file.
Native saves use a staged platform transaction. For legacy saves without history,
the following file replacement rules apply.
Packed catalogs replace their shared metadata ZIP atomically. Loose catalogs stage
both files before replacement and restore the originals after ordinary write errors;
they do not provide a two-file transaction across a process crash or power loss.
No persistent backup or snapshot is created. Save refreshes recognition indexes,
browser summaries and the visible fingerprint list.

## Let fold prepare the work

Select platforms and choose **Merge**. **Ready to merge** groups start
selected. **Your review** needs a decision. **Conflicts** block lossless
merging until you fix the data or choose another subset.

- **Compare** at least two included cards. Resolve field differences in
  the result editor. Excluded cards stay unchanged.
- **Agree & next** queues the group. **Keep separate** queues a rejection.
  **Skip for now** leaves it undecided. Changing the subset needs a new review.
- For a missing group, use **Select for merge** and open the last card.
  **Compare for merge** accepts 2–12 cards including the current one.
  Manual confirmation can cross automatic identity boundaries. It preserves
  provider evidence and records the decision under `fold.owner_reviews`.
  MAME uses snapshot bindings and excludes manual regrouping.

Only final apply writes. RomMeta rechecks all selected inputs, then commits
per platform. Earlier successes survive later failures. If refreshing the
remaining plan fails, use **Continue review** without repeating the write.

## Plan lifetime and writes

Return to **Operations** after closing the browser. Server restarts clear
jobs and receipts. Inactive receipts expire after 24 hours. Dismissing a
result leaves files intact. Queued work can be removed before it starts.
Only one catalog writer runs at a time.

[Local history](catalog-backups.md#local-history) survives restarts.
Enable it before saving and check the storage estimate. Card edits reverse
together. **Settings → Catalog history** previews undo and redo for a whole
transaction. Retained backups are a separate option.

## HTTP entry points

See [browser endpoints](catalog-api.md#browser-workflow-endpoints) and the
running server's `/docs` for request fields and limits.
