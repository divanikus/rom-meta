# Prepared translations and other derived variants

Use [v2 references](catalog-v2.md#interpretation) for new cards.
The examples below show v1. The [preparation helper](prepare-variants.md)
can create these records from reviewed relationships.

## Catalog records

```yaml
title: Example Quest
default_release: Example Quest (USA)
releases:
  Example Quest (USA):
    title: Example Quest
    regions: [USA]
  Example Quest (Japan):
    title: Example Quest Japan
    regions: [Japan]
    languages: [ja]

variants:
  English 1.0:
    title: Example Quest Translated
    kind: translation
    based_on: Example Quest (Japan)
    languages: [en]
    group: Example Translation Team
    version: '1.0'
    source:
      name: prepared-map
      entry_name: Source translation record
      relationship: reviewed-source-parent
```

Give each variant a safe, unique key and a `kind`. Omit `based_on` for
a game-only relationship. In v1 it can name a release or variant within
the same card. Empty values, missing parents, cycles and key collisions
are invalid.

In `fingerprints.yaml` use `variant` for the modified output and `release`
for the original. Replace sample sizes and hashes.

```yaml
items:
  - variant: English 1.0
    source:
      name: prepared-map
      entry_name: Source translation record
    file:
      name: Example Quest Translated.nes
      size: 123456
      sha1: '0123456789abcdef0123456789abcdef01234567'
```

## CHD identities

```yaml
items:
  - variant: English 1.0
    file:
      kind: chd-combined-sha1
      name: Example Quest Translated.chd
      sha1: '0123456789abcdef0123456789abcdef01234567'
```

CHD v5 bytes 84–103 hold the combined SHA-1. Optional size means logical
bytes. Keep whole-file, track and raw-data hashes separate.
`variant-chd-header` establishes a header match only.

Lookup requires `game_binding: true`. Each numbered CHD must match a
prepared variant of the same game. `disc_variants` retains per-disc
credits. The first disc supplies display metadata. M3U export requires
one compatible translation family.

## Inheritance and display

An exact base selects its own release. Game-only variants use the game's
metadata default. Child fields and `media/<variant-key>/` take priority
over parent overrides and inherited values. Translation credits and dates
stay separate from the original developer and release date.

Export reports `variant`, `variant_info` and `metadata_release`.
`selection: game` indicates fallback, `selection: base` an exact base,
and `from_variant` an override.

## Workflow and limits

```shell
rom-meta validate "/path/to/catalog"
rom-meta export --target es-de --platform nes --data-root "/path/to/catalog" --rom-root "/games/roms/nes" --out "/exports/nes-variants"
```

Check names, launch paths, media and provenance before adding `--apply`.
[Reader limits](export-scenarios.md#es-de-input-coverage) still apply.
A familiar filename cannot override a modified hash mismatch.
