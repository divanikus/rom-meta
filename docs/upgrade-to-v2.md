# Upgrading to RomMeta 0.5.0 and catalog v2

**You can upgrade RomMeta and keep your existing catalog.** Installing the
executable, opening the library and refreshing a DAT all leave the platform's
schema in place. You can migrate one platform at a time without importing the
DAT again or downloading metadata and artwork again.

| Starting point | What to do |
| --- | --- |
| Empty library | [Import a DAT](web-walkthrough.md#start-and-import). New platforms use v2 by default. |
| Existing v1 library | Keep using it, or follow the CLI steps below to organize editions and discs. |
| Existing v2 platform | Skip migration. You can [split editions inside a card](catalog-v2.md#split-editions-inside-a-native-card) later. |
| Another tool writes v1 only | Keep that platform on v1 until the writer supports v2. For a new legacy platform, pass `--schema 1` on both DAT preview and apply. |

## How to read a card

The game stays in its platform folder. Inside `game.yaml`, the game owns
**editions**, and each edition owns **releases**. Put information at the
narrowest level where it applies. For example, a US title can override the
edition title without changing what the European release displays.

| Where | Example | What belongs there |
| --- | --- | --- |
| Game | Orbit | Shared description and artwork |
| Edition | Original or Plus | A distinct published version with its own title, cover or provider record |
| Release | Plus for the US | A specific regional release, revision or disc set |
| Disc | Play disc, bonus disc | A disc referenced by a numbered slot in a release's `disc_set` |
| Variant | French fan translation | A translation or hack with its own file evidence and an optional `based_on` reference |

A cartridge release needs no disc list. A disc release can have one or
more slots, including optional bonuses and alternative pressings for the
same slot. One disc can appear in several sets. A
[separately distributed add-on](catalog-v2.md#separately-distributed-add-ons)
has its own card with `addon_for`. Only that special card uses
`schema_version: 3` in `game.yaml` with a v2 fingerprint register.

Mapping keys are local. Two editions can both have a release called `usa`.
The pair `edition` and `release` identifies the intended one within the card.
`default_edition` and `default_release` choose metadata defaults. They cannot
verify a ROM or choose a boot disc.

## Migrate one platform

1. Finish active jobs, stop `serve` and update the CLI and any other writers.
   Keep an independent backup. Try a separate catalog copy first. The examples
   use `./trial` as the catalog root and `Console` as the exact folder under
   `platforms/`. Substitute both values throughout.
2. Pause other writers and programs reading the files directly during apply,
   undo or redo. Keep `.rommeta/` and the platform on the same filesystem with
   file locks and replacement support. Migration stages metadata, including
   whole changed `metadata.zip` archives. Separate media stays in place.
   No hard links are required.
3. Inspect the input, then preview the proposed migration. Both commands are
   read-only.

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --json
rom-meta catalog migrate --data-root ./trial --platform Console --json
```

Read the plan even if the command succeeds. Check `converted`, `native` and
`holds`. A platform mixing v1 and v2, an empty platform or unresolved holds
can block migration. `noop: true` with all cards native means you are done.
Allow extra space above `cost.peak_bytes` for filesystem overhead and indexing.

**By default, ordinary v1 releases stay together in the `base` edition.**
A title containing “Plus” does not cause a split. To change placement, use
the [reviewed example below](#example-of-one-game-with-two-editions) before
applying. To check a specific card, run `catalog inspect` with the same root
and platform plus `--preview-v2 --json` and read `preview_v2`. For optical
platforms, see [disc assembly](catalog-v2.md#assemble-local-disc-sets) and
[disc review](catalog-v2.md#defer-disc-review).

### Apply and verify

Proceed only with a clear plan and a `revision`. Replace `REVISION` with that
value. These commands assume default placement. For a custom plan, repeat
every review and disc option from its preview. If you change
the inputs or switch from the trial to your actual catalog, preview again
there. Keep the review file unchanged between preview and apply.

```shell
rom-meta catalog migrate --data-root ./trial --platform Console --apply --revision REVISION --json
rom-meta catalog inspect --data-root ./trial --platform Console --json
rom-meta validate ./trial
rom-meta catalog history --data-root ./trial --platform Console --json
```

Look for `published: true` and save the transaction `id`. Check the editions,
release counts and fingerprints against your plan. Validation covers the
whole library. Repeating the migration preview should now show `noop: true`.
Before the next export, preview it with your usual profile and check title
and media choices. Migration leaves export profiles unchanged.

## Example of one game with two editions

Here is a complete synthetic v1 `platforms/Console/Orbit/game.yaml`. The fan
translation targets the US release of Orbit Plus.

```yaml
title: Orbit
default_release: usa
releases:
  usa: {regions: [USA]}
  plus-us: {title: Orbit Plus, regions: [USA]}
variants:
  fan:
    kind: translation
    based_on: plus-us
    languages: [fr]
```

Its `fingerprints.yaml` identifies one file. The digest is illustrative.

```yaml
items:
  - release: plus-us
    file: {name: Orbit Plus.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}
```

To place `plus-us` in a separate edition during migration, save this as
`editions.yaml` beside the trial root. This is a review decision for the
migrator. It stays outside the card.

```yaml
platform: Console
editions:
  - from: Orbit
    game: Orbit
    edition: plus
    title: Orbit Plus
    releases: [plus-us]
```

Use these commands **in place of the default migration commands** above.
Check that `preview_v2` puts `usa` under `base` and `plus-us` under `plus`.
Use the revision from the second command for the third.

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --review editions.yaml --json
rom-meta catalog migrate --data-root ./trial --platform Console --review editions.yaml --json
rom-meta catalog migrate --data-root ./trial --platform Console --review editions.yaml --apply --revision REVISION --json
```

The resulting `game.yaml` keeps the original keys for compatibility.
The translation now points to a specific edition and release.

```yaml
schema_version: 2
title: Orbit
default_edition: base
editions:
  base:
    default_release: usa
    releases:
      usa: {regions: [USA], legacy_keys: [usa]}
  plus:
    title: Orbit Plus
    releases:
      plus-us: {title: Orbit Plus, regions: [USA], legacy_keys: [plus-us]}
variants:
  fan:
    legacy_keys: [fan]
    kind: translation
    languages: [fr]
    based_on: {edition: plus, release: plus-us}
legacy_keys: [Orbit]
```

In `fingerprints.yaml` the file stays in a flat list. Its owner changes
from `plus-us` to the pair `plus` and `plus-us`.

```yaml
schema_version: 2
items:
  - edition: plus
    release: plus-us
    file: {name: Orbit Plus.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}
```

A fingerprint can also belong to a disc or a variant.
[A filename alone](catalog-v2.md#when-only-a-filename-is-known) is a hint.
Keep the patched file's fingerprints separate from those of its base.

## Undo, redo or recover

Migration records history automatically. Open **Settings → Catalog history**
on an editable server or use the CLI. For a completed migration, replace
`MIGRATION_ID` with its `id`. Check `eligible` and the affected files before
applying. Each preview supplies its own revision.

```shell
rom-meta catalog history undo MIGRATION_ID --data-root ./trial --json
rom-meta catalog history undo MIGRATION_ID --data-root ./trial --apply --revision UNDO_REVISION --json
```

To reapply the migration, use the **new transaction ID returned by undo**.

```shell
rom-meta catalog history redo UNDO_ID --data-root ./trial --json
rom-meta catalog history redo UNDO_ID --data-root ./trial --apply --revision REDO_REVISION --json
```

Later edits can block a reversal. Preserve those edits and inspect
[transaction history](catalog-backups.md#inspect-and-reverse-a-transaction).
If a write was **interrupted**, keep the journal, pending marker and staging
files. Stop other access and follow [interrupted migration recovery](catalog-backups.md#recover-an-interrupted-migration)
on the same host before attempting another write.

## Share a catalog

Share the platform's [portable files](catalog-storage.md), including referenced
cards and any media you want to distribute. Leave `.rommeta/`, credentials and
local settings out. Recipients can read the cards without your history.
Undo requires the matching files and local history.

See the [v2 reference](catalog-v2.md#document-pair) for the full document pair
and [release notes](releases/0.5.0.md) for other changes.
