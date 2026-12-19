# Portable metadata (v1)

For new catalogs use the [v2 reference](catalog-v2.md). See
[upgrading from v1](upgrade-to-v2.md) for a migration example.

## Layout

| Value | Location |
| --- | --- |
| Platform/game ID | Platform/game directory path |
| Release ID | Key in `game.yaml` |
| Game-wide media | `media/` |
| Release-specific media | `media/<release-id>/` |
| Provider candidate | Source suffix, e.g. `media/<release-id>/box-front.openvgdb.jpg` |
| Source redistribution policy | Root `source-policies.yaml` |

A game folder contains `game.yaml`, optional `fingerprints.yaml`,
media and notes. `_platform.yaml` and `_catalog.yaml` hold platform
metadata. Caches, indexes and generated exports are disposable.

## Packed platform storage

Use the same logical paths in [packed storage](catalog-storage.md).

## Convention Over Configuration

- Platform folders use authority system names, e.g. `Nintendo - Nintendo 64`.
  Game folders use the curated display title; release keys use authority entries,
  e.g. `Star Fox 64 (USA)`. MAME keys are short set names.
- Sanitize only unsafe path characters/edge cases: separators, control/invalid
  characters and Windows trailing dots/spaces. Preserve case, spacing and punctuation.
- DAT optical grouping retains content roles, unknown qualifiers and trial build
  discriminators; ordinary region/language/revision stays release metadata.
  See [regional content identity](regional-content-identity.md).

## Game And Release Model

Group regional versions, revisions and confirmed development releases
under one title. Keep independent games, supplements and compilations
separate.

```yaml
title: Star Fox 64
default_release: "Star Fox 64 (USA)"

releases:
  "Star Fox 64 (USA)":
    title: Star Fox 64
    regions: [US]
    languages: [en]
    authority:
      source: no-intro
      entry_name: Star Fox 64 (USA)

  "Lylat Wars (Europe)":
    title: Lylat Wars
    regions: [EU]
    languages: [en]
    authority:
      source: no-intro
      entry_name: Lylat Wars (Europe)

sources:
  openvgdb:
    matches:
      - release: "Star Fox 64 (USA)"
        title: "Star Fox 64"
        region: "USA"
        genres: ["Action", "Shooter", "Rail"]
```

## Titles

The game title labels the card. Official regional titles belong on
releases. Use `aliases` for reviewed alternative names. Name matches
cannot verify files. See [display names](offline-export.md#display-names).

## Named manual sources

A named source uses `sources.manual.<id>.matches`. Its label lives in
`config/curation.yaml`. Renaming preserves the ID used in profiles.
See [manual sources](catalog-editing.md#named-manual-variants).

## Derived Variants

Keep modifications in `variants` with separate output fingerprints.
See [translations and hacks](catalog-variants.md).

## Fingerprints

`fingerprints.yaml` describes the bytes of a specific file or dump.
Always identify the representation. Use real sizes and hashes in place of
these placeholders.

```yaml
items:
  - id: no-intro.star-fox-64.usa
    release: "Star Fox 64 (USA)"
    source:
      kind: dat
      name: No-Intro
      system: Nintendo - Nintendo 64
      entry_name: Star Fox 64 (USA)
    file:
      name: Star Fox 64 (USA).z64
      size: 12582912
      crc32: "00000000"
      md5: "00000000000000000000000000000000"
      sha1: "0000000000000000000000000000000000000000"
    dump:
      status: verified
      format: z64
```

## Multi-disc editions

Declare preferred release keys and interchangeable alternatives in
`disc_sets`. A later slot may use `card` to reference another folder on
the same platform. The companion keeps its own files and authority.

```yaml
disc_sets:
  Example (USA):
    discs:
    - number: 0
      preferred: Example (USA) (Disc 0)
    - number: 1
      preferred: Example (USA) (Disc 1)
      alternatives:
      - Example (USA) (Disc 1) (Alternate)
```

Folder recognition requires one member per slot. Names and aliases
supply metadata evidence only. A fold involving an incoming companion
reference can require review.

### Inferred sets

Import and [backfill](cli-workflow.md#1-initialize-and-import-a-dat)
can mark sets with `inference.rule: authority-disc-number-v1`. Existing
declarations survive refresh. Remove `inference` to take manual ownership.
Check missing members, overlaps and competing pressings.

## Media

Keep shared files in `media/` and release-specific ones under
`media/<release-key>/`. Add the source suffix before the extension.
Number distinct candidates for one role.

```text
media/box-front.launchbox.jpg
media/logo.launchbox.png
media/gameplay-video.usa.emumovies.mp4
media/box-front.usa.openvgdb.jpg
```

An explicit source artwork category is preserved as a `variant-<value>`
qualifier immediately before the source suffix:

```text
box-front-01.usa.variant-original.launchbox.jpg
box-front-02.usa.variant-reconstructed.launchbox.png
box-front-03.usa.variant-fanart.launchbox.jpg
```

An artwork qualifier records a provider category. Unlabelled images
remain eligible. Preserve exact paths in [reviewed media overrides](offline-export.md#reviewed-artwork-files).
A directory immediately under `_fold` does not identify a release.

## Media Provenance And Rights

Check `source-policies.yaml` before sharing. Derived media inherits the
most restrictive input rights. The following example sets the source policy.

```yaml
schema_version: 0

default:
  media:
    redistributable: false
    scope: review

sources:
  emumovies:
    media:
      redistributable: false
      scope: personal
      license: emumovies-member-terms
```

## Naming Authorities

Use No-Intro for cartridge and digital releases, Redump for optical
media and MAME for arcade sets. Preserve names, checksums and source IDs
together. See [content identity](regional-content-identity.md).

## MAME And Arcade

Cards live under `platforms/Arcade/`. The logical family belongs on the
game, hardware and snapshot on the release. Preserve
[MAME bindings](arcade-import.md#durable-data) alongside the platform.

## Source Edition Relationships

Keep source-specific relationships and IDs with their original matches.
A provider's edition link alone cannot authorize a merge.

```yaml
relationships:
  - type: expanded_edition_of
    target_id: "100"
    source_field: parent_game
```

### Game cards and development releases

Demos, previews and prototypes retain their release details.
Record explicit fold decisions alongside the game.

```yaml
fold:
  ignore_evidence:
    - "screenscraper.screenscraper_id=752"
```

This excludes the listed ID from fold evidence on this card only.

## Reviewed foreign provider references

`manual.provider_references.igdb` is a list of curated Hasheous-reference decisions:
`source: hasheous`, `from_id`, `action: suppress|replace`, optional replacement
`to_id`, `reason` and public HTTPS `evidence` URLs. Keep raw source IDs/signatures.
This is card-level game identity, never an exact-release verification claim.
Own provider snapshots still own their identity; contradictory own IDs remain
errors. The [reviewed link workflow](igdb-links.md) records minimal official
identity snapshots separately from descriptions/ratings/media.
