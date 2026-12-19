# Portable catalog schema 2

A RomMeta card describes one game on one platform. In v1, the card
listed all releases together. When an expanded edition came out in
several regions, there was no place to record what those releases
had in common.

Schema v2 adds an **edition** between the **game** and its **releases**.
You can write one description for the game, choose a cover for each
edition and give each regional release its local title.

## Examples

- **Two editions.** On the Mega Drive, RomMeta gave *Mortal Kombat 3*
  and *Ultimate Mortal Kombat 3* the same title, making them look like
  duplicates. Each edition can now keep its own title on the same card.
- **Three regional releases.** On SNES, *Contra III: The Alien Wars* (USA),
  *Contra Spirits* (Japan) and *Super Probotector: Alien Rebels* (Europe)
  belong to one edition. An exporter can use the title of the matched release.
- **One release on four discs.** The Japanese PlayStation release of
  *Final Fantasy VII International* includes three game discs and an
  optional *Perfect Guide* disc.

[Upgrade from v1](upgrade-to-v2.md) · [Import a DAT](#import-and-refresh-an-isolated-v2-platform) · [Split editions](#split-editions-inside-a-native-card) · [Review discs](#prepare-v2-disc-proposals)

## Document pair

`platforms/Console/Orbit/game.yaml` shows two editions. The original uses
two discs and accepts a second pressing. Hacks and translations belong
to the game. Here a fan translation targets the US release of Orbit Plus.

```yaml
schema_version: 2
title: Orbit
description: Shared
publisher: Team
default_edition: plus
editions:
  original:
    releases:
      europe:
        disc_set:
          boot: 1
          discs:
            - {number: 0, label: "00", role: opening, disc: opening}
            - {number: 1, label: "I", disc: game, alternatives: [alt]}
  plus:
    title: Orbit Plus
    description: Plus only
    default_release: usa
    sources:
      manual:
        matches: [{targets: [{edition: plus, release: usa}], title: Owner}]
    releases:
      usa:
        publisher: Studio
        regions: [USA]
        legacy_keys: [Orbit Plus (USA)]
        authority: {source: example, entry_name: Orbit Plus (USA), serial: '0001'}
discs:
  opening: {}
  game: {}
  alt: {}
variants:
  fan:
    kind: translation
    author: Community
    based_on: {edition: plus, release: usa}
```

`fingerprints.yaml` records files by release, variant or disc. These
sample checksums are illustrative.

```yaml
schema_version: 2
items:
  - id: source
    edition: plus
    release: usa
    file: {size: 120, sha1: '1111111111111111111111111111111111111111'}
  - variant: fan
    file: {size: 122, sha1: '2222222222222222222222222222222222222222'}
  - disc: opening
    file: {name: opening.cue, size: 64, sha1: '3333333333333333333333333333333333333333'}
  - disc: opening
    file: {name: opening.bin, size: 456, sha1: '4444444444444444444444444444444444444444'}
```

Store one copy of each document, loose or [packed](catalog-storage.md).
Share referenced cards and media with the platform. Keep local history,
credentials and settings private.

## Interpretation

| Field | Rule |
| --- | --- |
| `schema_version` | Omitted or `1` reads v1. Use integer `2` for v2. Only [add-ons](#separately-distributed-add-ons) use `3`. Their fingerprint register stays v2. |
| `title`, `editions` | Both required. Use `editions: {}` for disc-only or variant-only inventory. Each edition needs a release. A direct release may be `{}`. |
| Mapping keys | Exact and local. Quote numbers and labels. Reject duplicate keys, aliases, YAML merges and multiple documents. |
| `default_edition`, `default_release` | Implicit only for a single choice. Metadata falls back from release to edition to game. Defaults neither verify files nor pick a boot disc. |
| `variants` | Require `kind`. Omit `based_on` for the game or reference a local edition, edition and release, disc or variant. No cycles. Keep patch and output evidence separate. |
| `sources.<provider>.matches` | Inherit the enclosing scope. Nonempty `targets` can narrow it using the same reference forms as `based_on`. |
| `fingerprints.yaml` | Optional. Each item names one direct release, disc or direct variant. Record shared files once on their owner. Optional row IDs must be unique. |
| `legacy_keys` | Preserve unambiguous aliases when renaming. Update dependent references. Extensions retain YAML values, formatting may change. |
| Specialist releases | Use one of `mame`, `scummvm` or `other`. Launch support depends on the frontend. |

### When only a filename is known

`{variant: fan, file: {name: Orbit-fr.bin}}` is a hint. Omit paths and
unknown checksums. Add a positive byte size and SHA-1 or SHA-256 to the
same row when available. Keep [CHD header evidence](catalog-variants.md#chd-identities)
separate from whole-file hashes.

### One disc shared by two editions

A release can use `disc_set` with 1–32 slots, a variant with 2–32.
Number consecutively from 0 or 1. Keep original labels such as `"00"`,
`"B"` or `"II"`. Each disc may occur once per set and in several sets.

```yaml
schema_version: 2
title: Orbit
default_edition: base
editions:
  base:
    releases:
      original:
        disc_set:
          discs: [{number: 1, disc: game}]
  boxed:
    releases:
      goty:
        disc_set:
          discs:
            - {number: 1, disc: game}
            - {number: 2, disc: installer}
discs:
  game: {}
  installer: {}
```

The first slot is local. An ordinary release may start with optional
external slot 0 before required local slot 1. Later slots can reference
`{number: 2, card: Bonus, disc: extra}` on the same platform. Alternatives
belong to the same owner. A disc on `hold` cannot fill a slot.

### Optional disc slots

```yaml
disc_set:
  discs:
    - {number: 1, disc: main}
    - {number: 2, disc: trailer, role: video, optional: true}
```

Slots are required by default. `optional: true` covers all pressings of a
slot. Keep at least one required slot. Both `boot` and the first playlist
member must be required. A bonus alone cannot select the release.
See [export coverage](offline-export.md#optional-disc-coverage).

### Separately distributed add-ons

Give an independently issued supplement its own card. Use the exact
sibling folder as parent, never a path, self-reference or another add-on.

```yaml
schema_version: 3
title: Orbit Voice Packs
addon_for: {card: Orbit}
default_edition: base
editions:
  base:
    default_release: vol-1
    releases:
      vol-1: {title: First voice pack}
      vol-2: {title: Second voice pack}
      vol-3: {title: Third voice pack}
```

Inspection shows `addons` on the parent. A missing parent leaves the
add-on in inventory with `addon_unresolved: true`. Resolve it before
migration. Update older clients before sharing these cards.

### Selection rules

- For an exact match, check representation, byte size, strong digest and
  all supplied checksums. Multiple owners remain ambiguous. A set needs
  one match per required slot. A manual binding applies to one export.
- Put shared artwork in `media/` and edition artwork in `media/<edition>/`.
  Qualify release overrides with `edition`. A colliding media folder is
  ambiguous unless a release and its only required local disc share the
  exact key with no alternatives. The release then owns it.
- LaunchBox groups by edition. RomM groups by [native provider IDs](../examples/romm-importer/README.md#native-v2-editions-and-romm-gallery-grouping)
  and can combine editions.

## Inspect a platform

```shell
rom-meta catalog inspect --data-root /catalog --platform Console --json
```

Use the exact platform folder. Inspection reads the whole platform,
including companions, without writing or contacting providers. A leading
underscore is valid on a game folder. Broken references can stop inspection.

### Use native cards in a trial catalog

Run `rom-meta validate ./trial`. Use matching server and client builds.
Choose the edition in the [editor](catalog-editing.md#edit-releases-and-fingerprints)
or restrict [fetch](fetch.md) with `--edition`. Preview the [export](frontend-export.md)
to check names, media and release selection. The HTTP API remains at `/v1`.

## Import and refresh an isolated v2 platform

New platforms default to v2. Refresh keeps the existing schema, placement,
keys, defaults, variants and provider data. An explicit conflicting
`--schema` stops import. [MAME](arcade-import.md) and [ScummVM](scummvm.md)
follow the same version policy.

```shell
rom-meta dat import Console.dat --schema 2 --data-root ./trial --review decisions.yaml --history
rom-meta dat import Console.dat --schema 2 --data-root ./trial --review decisions.yaml --history --apply
rom-meta catalog inspect --data-root ./trial --platform Console --json
rom-meta dat import Console.dat --schema 2 --data-root ./trial --history
```

Omit `--review` for default grouping. This optional `decisions.yaml` moves
a fresh DAT bundle under Orbit and adds a translation.

```yaml
platform: Console
editions:
  - from: Orbit Plus
    game: Orbit
    edition: plus
    title: Orbit Plus
variants:
  - game: Orbit
    kind: translation
    languages: [en]
    file: {name: 'Plus English.bin'}
    based_on: {edition: plus, release: 'Orbit Plus (USA)'}
```

- Use exact fresh folders for `from` and `game`. A whole edition moves
  with its discs. Use `releases` to move a subset of direct releases.
  Rows run in order. Refresh must agree with existing ownership.
- For a variant outside the DAT, set `new_game_title` and a new `game`.
  Keys default to `name` or the filename stem. Keep the key when adding hashes.
- Check missing rows, ambiguous destinations and changed inventories.
  A changed dump blocks refresh. A rename moves references and media.
  Only affected media needs staging.

## Split editions inside a native card

```shell
rom-meta catalog edition-apply --data-root ./catalog --platform Console --template > editions.yaml
rom-meta catalog edition-apply --data-root ./catalog --platform Console --decisions editions.yaml --json
rom-meta catalog edition-apply --data-root ./catalog --platform Console --decisions editions.yaml --apply --revision <preview-token>
```

Review the proposed groups and edit `editions.yaml`. Move selected direct
releases from `base` into a new edition on the same card. Leave at least
one in `base`. Sets and specialized bindings require separate review.

```yaml
platform: Console
editions:
  - from: Orbit
    game: Orbit
    edition: plus
    title: Orbit Plus
    base_title: Orbit
    releases: [Orbit Plus (USA), Orbit Plus (Europe)]
```

Provider targets, fingerprints and variant bases follow the release.
Check external profiles separately. Apply records one transaction per platform.

## Migrate an isolated platform

Follow the [migration and rollback steps](upgrade-to-v2.md#migrate-one-platform).
Pause writers and direct readers. Keep the platform and `.rommeta/` on the
same filesystem with locking and replacement support. Case-distinct siblings
require case-sensitive storage. Allow space for changed metadata archives
and history. Separate media stays in place. Hard links are unnecessary.

### Reading legacy cards

Inspection projects v1 into `base` without writing. Declared sets survive.
A companion link can identify an unlabeled disc. Its evidence follows the
disc. Repeated DAT IDs alone cannot merge records.

### Preview v1 reference migration

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --json
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --review split.yaml --profile export.yaml --json
```

Read `preview_v2` for each input card. `native` already uses v2, `projected`
passed conversion and `held` needs review. A colliding set gets a suffix
such as `(set 2)`. The physical key stays intact. Use the [edition review example](upgrade-to-v2.md#example-of-one-game-with-two-editions)
for `split.yaml`. The optional `--profile` previews media overrides without
editing the profile. Check ambiguous owners.

### Migrated display metadata

A sole external companion may keep `legacy_default_release` for display.
A set can inherit regions only when all local members and alternatives
agree and no external slots exist. Migrated game-only variants with
legacy keys and one edition can fill display gaps from a resolved default.
`from_release` identifies the donor. Display fallback grants no provider ID.

### Assemble local disc sets

Add `--assemble-disc-sets` to preview and apply. Check `assembled_disc_sets`.
Each remaining fragment must fit exactly one local Redump group with
matching release details, consistent totals and a distinct SHA-1 or SHA-256
per slot. Groups need 2–32 consecutive positions. A contiguous sequence
may still lack its final disc. Check boot, extras and pressings separately.

### Defer disc review

`--defer-disc-review` preserves unassigned discs and ambiguous physical
defaults in `migration_review`. Existing sets stay intact. Deferred discs
retain files and references but cannot fill playable slots. Deferral cannot
override broken links, stale decisions or unrelated holds.

## Prepare v2 disc proposals

```shell
rom-meta catalog disc-review --data-root ./trial --platform Console
rom-meta catalog disc-review --data-root ./trial --platform Console --platform Handheld --json
```

Only deferred cards enter this report. `candidate` passed local checks,
`review` needs a decision, `partial` leaves fragments, `unresolved` has no
reliable grouping and `blocked` has a hold. Check region, build, purpose
and completeness. Position `-1` is unknown. Zero is a valid slot.

### Recheck earlier pending reviews

```shell
rom-meta catalog disc-review --data-root ./trial --platform Console --original-root ./original --review pending.yaml --review companions.yaml --json
```

Use pending disc rows only. Both current documents must match the replay
of the original migration byte for byte. Historical proposals are advisory.

### Apply confirmed v2 disc proposals

```shell
rom-meta catalog disc-apply --platform Console --data-root ./trial --template > decisions.yaml
```

Review one platform at a time. Delete postponed rows. For each accepted
row change only `confirmed` to `true` after checking slots and defaults.

```shell
rom-meta catalog disc-apply --platform Console --data-root ./trial --decisions decisions.yaml --json
rom-meta catalog disc-apply --platform Console --data-root ./trial --decisions decisions.yaml --apply --revision <preview-revision> --json
```

Use the preview revision with unchanged inputs. A stale or unconfirmed
row blocks the batch. Keep the transaction ID for [undo or recovery](catalog-backups.md#local-history).

### Publish explicit native disc decisions

```shell
rom-meta catalog disc-review --data-root ./trial --platform Console --draft-sets > pending.yaml
```

For custom decisions, edit the draft and save as `reviewed.yaml`.
Use current `source_sha256` values from `disc-review --json`. Outside
the queue, hash the two uncompressed documents separately with SHA-256
(empty bytes for a missing register). Hash the lowercase hex digests
joined by one ASCII space, game first.

```yaml
platform: Console
disc_sets:
  - game: Story
    source_sha256: "<current native document pair hash>"
    confirmed: false
    sets:
      - name: Complete
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (Disc 1)}
          - {number: 2, disc: Story (Disc 2), optional: true}
```

Keep all affected slots and sibling sets. Explicit boot selection is
unsupported here. For a partial decision, list every leftover key once
in `remaining_discs`. Only complete local sets of deferred members qualify.
Rescan before deciding the rest. Set `confirmed: true` after review.

```shell
rom-meta catalog disc-apply --platform Console --data-root ./trial --reviewed reviewed.yaml --json
rom-meta catalog disc-apply --platform Console --data-root ./trial --reviewed reviewed.yaml --apply --revision <preview-revision> --json
```

## Review disc exceptions

For **v1 migration**, generate the draft below. For **existing v2 cards**,
use [explicit decisions](#publish-explicit-native-disc-decisions).
DAT import rejects disc decisions.

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --assemble-disc-sets --review-template > review.yaml
rom-meta catalog migrate --data-root ./trial --platform Console --assemble-disc-sets --review review.yaml --json
```

Keep `platform`, `game` and `source_sha256`. Resolve every gap, duplicate
and unknown position. Count optional discs in `expected_discs`. Confirm
only complete decisions. Preview again after any change. Disc decisions
precede edition placement.

### Reference a disc on another card

Add `card` and that card's `source_sha256` to its slot. Use one parent per
companion. Keep a required local slot on the parent. The donor retains
its files and cannot participate in another decision in this batch.

### Make an unnumbered release the primary disc

Use a required `main: true` in position 1 only when all later slots
are recognized optional supplements.

```yaml
- name: Orbit (USA) (set 2)
  expected_discs: 2
  discs:
    - {number: 1, disc: Orbit (USA), main: true}
    - {number: 2, disc: Orbit (USA) (Bonus Disc), optional: true}
```

### Choose a logical default for a shared disc

Set `default_release` to a release owning the old physical default only
when several releases share it. This choice leaves `boot` unchanged.

### Bundled extras and separate add-ons

Use `optional: true` for a bundled extra. For a separate issue replace
`sets` with `addon_for: {card: Orbit, releases: [Voices]}` and list all
its local fragments. Native decisions also need the parent pair hash
in top-level `addon_sources`.

### Alternate pressings in an existing set

```yaml
add_alternatives:
  - set: Orbit (USA)
    number: 1
    disc: Orbit (USA) (Disc 1) (Alt)
```

Verify interchangeability with the existing slot. A mastering label
alone is insufficient. `full-track-sha1-size` compares complete track
inventories including repeats, excluding cue sheets and track order.

### Standalone numbered releases

Put exact keys of independently usable volumes in `standalone`. Exclude
them from slots and alternatives. Verify printed totals before confirming.

### Disc subtitles in the draft

PlayStation and Saturn subtitles can suggest a group. Verify the edition,
disc order and roles against the actual release.

### A separately titled second disc

A caption such as `Photo Album` can suggest a companion. Confirm whether
it was bundled and whether it is required. Leave unknown boot choices unset.
