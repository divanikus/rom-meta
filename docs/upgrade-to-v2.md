# Upgrading to RomMeta 0.5.0

**Already using v1?** You can keep it. New platforms use v2 by default.
Refreshing a DAT preserves the platform's format. [Migrate one platform](#migrate-one-platform)
to organize editions and discs without fetching metadata again.

## How to read a card

| Level | Example | What it holds |
| --- | --- | --- |
| Game | Orbit | Shared title, description and artwork |
| Edition | Orbit Plus | Its own title, cover and provider matches |
| Release | Plus (USA) | A region, revision or disc set |
| Disc | Bonus disc | A disc referenced by a release's `disc_set` |

Hacks and translations live under `variants`. Each can have its own
fingerprints and name its base with `based_on`. Two editions can both have a
`usa` release. Use the edition and release keys together.

## Migrate one platform

Back up the catalog and try a copy first. Replace `./trial` with the catalog
root and `Console` with the exact folder under `platforms/`. Stop `serve` and
other tools accessing the files. Update all writers before using v2.
Keep `.rommeta/` and the platform on the [same filesystem](catalog-v2.md#migrate-an-isolated-platform).

**1. Preview**
 By default, ordinary releases stay in the `base` edition.
You can [split them later](catalog-v2.md#split-editions-inside-a-native-card)
or [specify editions now](#example-of-one-game-with-two-editions).

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --json
rom-meta catalog migrate --data-root ./trial --platform Console --json
```

**2. Apply and verify**

Stop if `holds` are unresolved or `revision` is missing.
If `noop` is true, the platform needs no changes. Allow space above
`cost.peak_bytes`. Separate media stays in place, even without hard links.

Replace `REVISION` with the preview's `revision`. Keep the same options and
files. Preview again if you change the catalog root or inputs.

```shell
rom-meta catalog migrate --data-root ./trial --platform Console --apply --revision REVISION --json
rom-meta catalog inspect --data-root ./trial --platform Console --json
rom-meta validate ./trial
rom-meta catalog history --data-root ./trial --platform Console --json
```

Check `published: true`, save the transaction `id` and compare the edition,
release and fingerprint counts with your plan.

**Undo and redo**

Open **Settings → Catalog history** or use the
[CLI](catalog-backups.md#inspect-and-reverse-a-transaction). Undo uses the
migration ID. Redo uses the new ID returned by undo.

**Interrupted migration?** Keep the journal and staged files. Follow
[recovery](catalog-backups.md#recover-an-interrupted-migration) before writing again.

## Example of one game with two editions

In v1, Orbit and Orbit Plus share a release list. The French translation
targets `plus-us`. To give Plus its own edition, save this as `editions.yaml`
and add `--review editions.yaml` to **both** `catalog migrate` commands above.

```yaml
platform: Console
editions:
  - from: Orbit
    game: Orbit
    edition: plus
    title: Orbit Plus
    releases: [plus-us]
```

**Before** · `game.yaml` (v1)

```yaml
title: Orbit
default_release: usa
releases:
  usa: {regions: [USA]}
  plus-us: {title: Orbit Plus, regions: [USA]}
variants:
  fan: {kind: translation, based_on: plus-us, languages: [fr]}
```

**After** · `game.yaml` (v2)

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

The translation and file now point to `plus` / `plus-us`. The checksum is unchanged.

<details>
<summary>Compare fingerprints.yaml before and after</summary>

```yaml
items:
  - release: plus-us
    file: {name: Orbit Plus.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}
```

```yaml
schema_version: 2
items:
  - edition: plus
    release: plus-us
    file: {name: Orbit Plus.bin, size: 12, sha1: '1111111111111111111111111111111111111111'}
```

</details>

To [share a catalog](catalog-storage.md), include referenced cards and media.
Leave out `.rommeta/`, credentials and local settings.
