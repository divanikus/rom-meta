# MAME Arcade Import

Import official MAME listxml as `platforms/Arcade/<game>/`. Each card
keeps its logical family in `arcade.platform`. The XML root determines
the importer, including for ZIP members.

## Preview And Apply

Use a new report filename for each command. Preview and apply the same
selection. Omit `--sets` on both for all eligible sets.

```shell
rom-meta init <catalog-root>
cd <catalog-root>
rom-meta dat import <mame.xml-or-zip> --sets sf2,sf2ua,mslug,mslug2,kinst --report <new-plan.json>
rom-meta dat import <mame.xml-or-zip> --sets sf2,sf2ua,mslug,mslug2,kinst --report <new-apply.json> --apply
rom-meta validate .
```

Use `--member` for ZIPs with several XML files. New platforms default to
[v2](catalog-v2.md). Refresh keeps the schema. MAME import does not accept
`--history`, `--review` or a platform other than Arcade. Back up before
broad changes.

## Classification Acquisition

RomMeta needs the exact Progetto-SNAPS version for this build. It checks these sources in order.

1. Explicit `--classifications <zip>`.
2. Verified durable snapshot matching input SHA256 and MAME version.
3. Validated `.rommeta/cache/arcade/mame/<version>/` under the data root.
4. Versioned HTTPS download from Progetto-SNAPS.

`--offline` disables download; applied snapshots survive cache deletion.
Conflicting snapshot hashes need explicit selection. Corrupt snapshots/cache fail
rather than silently selecting other bytes.

Preview may download support data. Apply pins the classification ZIP,
source and routing by SHA-256. These hashes check local bytes only.

## Selection And Folding

Reports include classification, hardware, proposed grouping and bindings.
An absent, excluded or unresolved selected set blocks apply. Naming uses
all eligible sets even when importing only a clone.

`--fold` is on by default. Use `--no-fold` for separate cards. Automatic grouping follows eligible
`cloneof` ancestry within one logical platform. Different drivers need
a shared board, reviewed family or verified clone relationship. A shared
driver, title, provider ID or `romof` dependency alone proves nothing.
Check bootlegs, hacks and distinct content editions separately.

## Scope And Routing

Classification comes first. BIOS and devices are dependencies.
Non-runnable, home, mechanical and deferred entries stay outside game
cards. Missing or conflicting classifications need review. Unmapped
eligible games use `Arcade - Other`.

`--platform-map <json>` overrides routing. Exact sets take priority,
then driver-scoped `source_sets`. BIOS and whole-driver rules must agree.
Resolve missing dependencies and cycles before applying.

```json
{
  "version": 1,
  "platforms": {
    "Arcade - Example - Board": {
      "kind": "hardware",
      "naming_evidence": "Local reviewed hardware reference"
    }
  },
  "sources": {"example/board.cpp": "Arcade - Example - Board"},
  "bios": {},
  "sets": {}
}
```

Use `source_sets` for a driver that spans several boards.

```json
{
  "version": 1,
  "source_sets": {
    "sega/system1.cpp": {
      "wboy": "Arcade - Sega - System 1",
      "wboysys2": "Arcade - Sega - System 2"
    }
  }
}
```

Logical names start with `Arcade - ` and require `kind` and `naming_evidence`.
`families` maps hardware to declared hardware platforms. No chains or cycles.

| Logical platform in each card | Hardware labels grouped |
| --- | --- |
| Sega - System 16 | System 16A, 16B, 16C |
| Sega - System 32 | System 32, Multi 32 |
| Namco - NA | NA-1, NA-2 |
| Namco - NB | NB-1, NB-2 |
| Namco - System 22 | System 22, Super System 22 |
| Namco - System 23 | System 23, Super System 23, System 23 Evolution 2 |
| Irem - M72 | M72, M81, M82, M84, M85 |

## Durable Data

```text
<data-root>/
  platforms/
    Arcade/
      _platform.yaml
      _catalog.yaml
      Street Fighter II - The World Warrior/
        game.yaml
        fingerprints.yaml
  bindings/romsets/mame/<version>-<digest>/
    _source.yaml
    mame.zip
    classifications.zip
    routing.json
    catalog.yaml
    catalog-planned.yaml
```

Uncompressed input stays as `mame.xml`. `_source.yaml` pins source,
classification and routing. A change creates a different snapshot.
`catalog.yaml` maps short names to card, release and v2 edition.

<details>
<summary>Card fields</summary>

```yaml
arcade:
  platform: Arcade - Namco - NA
  kind: hardware
  naming_evidence: "RomMeta catalog family grouping; pinned MAME hardware notes"
title: Emeraldia
schema_version: 2
editions:
  base:
    default_release: emeralda
    releases:
      emeralda:
        title: Emeraldia (World)
        mame:
          hardware: Arcade - Namco - NA-2
      emeraldaj:
        title: Emeraldia (Japan)
        mame:
          hardware: Arcade - Namco - NA-1
```

</details>

## Refresh, Recovery And Limits

- Refresh uses MAME identity and keeps omitted releases. A new clone needs
  one unambiguous placement. Conflicting family, card or edition changes
  block the write. Use a fresh catalog to experiment with new grouping.
- Keep the Arcade directory and its bindings together. The directory
  swap and binding publication are separate writes. Preserve the reported
  original and stage after a failure. For missing `catalog.yaml`, inspect
  `catalog-planned.yaml` and rerun the same input after fixing the error.
  See [crash recovery](catalog-backups.md#inspect-after-a-process-crash).
- `validate` checks source hashes, hardware, logical family, releases
  and fingerprint agreement. Unqualified legacy bindings must identify
  a single edition.
- FBNeo, Software Lists, cross-version set renames and hardware relocation
  are outside this workflow. [Set-name export](export-scenarios.md) cannot
  verify BIOS, CHDs or gameplay.

## Folding Existing Arcade Cards

For older v1 imports with separate cards, run from the catalog root.

```powershell
rom-meta catalog fold --platform Arcade --details
rom-meta catalog fold --platform Arcade --apply
```

Fold uses the accepted snapshot offline and updates bindings. Use
`--match` to limit whole groups or `--keep-backup` to retain originals.
Stop writers before applying. Conflicting media, multiple snapshots and
splits need review. `--interactive` and `--review-plan` hold MAME groups.

## Metadata and Media

Preview `rom-meta fetch --platform Arcade` before adding `--apply`.
Configure [providers](source-setup.md) first.

| Provider | Required evidence |
| --- | --- |
| ScreenScraper, EmuMovies | Exact imported set. Artwork limits count packages. |
| LaunchBox | Family or Arcade section and optional Mame.xml names |
| Hasheous | Component SHA-1, system and set in `MAMEArcade` |
| IGDB | Independent checks of platform, region, ports and unofficial versions |
| OpenVGDB | Exact `<set>.zip` in Arcade |
