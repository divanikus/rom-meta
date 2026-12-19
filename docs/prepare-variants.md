# Prepare translations and hacks

`prepare-variants` links published or locally verified outputs to
catalog games. It reads local metadata snapshots and writes a separate
catalog. No ROMs are needed for [source discovery](#discover-and-review-a-source-library-without-roms).

## Run the standalone helper

Extract the standalone helper from [Releases](https://github.com/divanikus/rom-meta/releases).
Run it in PowerShell, or use `./prepare-variants` on Linux after `chmod +x`.

```powershell
.\prepare-variants.exe --catalog "D:\RomMetaWork\catalog" --sources "D:\RomMetaWork\sources" --discover "D:\RomMetaWork\review"
.\prepare-variants.exe --review "D:\RomMetaWork\review"
.\prepare-variants.exe --workspace "D:\RomMetaWork\review" --out "D:\RomMetaWork\prepared"
```

Replace the paths. The third command previews. Add `--apply` only after
review. To build the helper yourself, run from the source checkout.

```shell
go build -trimpath -o bin/prepare-variants.exe ./scripts/prepare-variants
```

## Download the source metadata

Start with a catalog of original games and a separate directory for
local source snapshots. Keep credentials, ROMs and patches outside that
directory.

For English translations, open [Omni-Games DAT files / OmniScope](https://omni-games.info/datfiles.php),
filter by `[T-En] Collection` and select your systems.

| Your system | Collection to select | Browse the collection |
| --- | --- | --- |
| NES / Famicom | Nintendo - Famicom [T-En] Collection | [NES](https://omni-games.info/omnidat_details.php?datid=DAT-C86E4ED2) |
| PS1 | Sony - PlayStation [T-En] Collection | [PS1](https://omni-games.info/omnidat_details.php?datid=DAT-87068337) |
| PS2 | Sony - PlayStation 2 [T-En] Collection | [PS2](https://omni-games.info/omnidat_details.php?datid=DAT-3DCF30C6) |
| Saturn | Sega - Saturn [T-En] Collection | [Saturn](https://omni-games.info/omnidat_details.php?datid=DAT-A81D3E21) |

### Sources for hacks and original-game relationships

| Source | Files to keep |
| --- | --- |
| [Gaming Alexandria](https://www.gamingalexandria.com/wp/frontend-project/) | Full Famicom GA T-En DAT. The 1G1R edition omits alternatives. |
| [Romhack Archive](https://github.com/videogame-archive/romhack-archive) | `database/platform/base-ROM/output-ROM/romhack.json` with its hierarchy intact |
| [HackHash](https://hackhash.darkblood.uk/api/entries/export?format=detailed) | Detailed JSON with `machines[].details.baseRom` |

Romhack Plaza has no adapter. Automatic inspection skips XML members or
metadata files over 32 MiB and ZIPs over 256 MiB. Explicit oversized inputs fail.

```text
snapshots/
  translations/       # downloaded XML DATs or ZIPs of DATs; filenames are arbitrary
  gaming-alexandria/  # optional full GA translation DAT
  romhack-archive/    # extracted metadata; can be used without translation DATs
    database/...
  hackhash-detailed.json  # detailed export; can be used on its own
```

## Discover and review a source library without ROMs

```shell
prepare-variants --catalog "/catalog-snapshot" --sources "/snapshots" --discover "/work/translation-review"
prepare-variants --review "/work/translation-review"
prepare-variants --workspace "/work/translation-review" --out "/work/variant-catalog" --media artwork
```

1. **Discover** recursively scans supported sources into a new workspace.
   Use repeated `--dat` paths to restrict outputs. Other snapshots can
   still supply parent evidence. DAT definitions take priority.
2. **Review** unresolved links in the terminal. Exact output hashes identify
   modified files. Parent claims use published base hashes or complete
   names and aliases. Several releases can identify one game. Conflicting
   parents need review. Multi-payload groups remain unsupported.
3. **Preview** ready links. Check `report.json` and `holds` in `links.json`.
   Held entries stay out of staging. Empty selections fail.

| Input | Action |
| --- | --- |
| A candidate number | Select that existing game |
| `f text` | Search names within the source platform; results still need selection |
| `b Game folder` | Select an existing exact catalog game key |
| `b psx/Game folder` | Explicitly select a game on another catalog platform |
| `n Original title` | Prepare a new original metadata anchor, with an unspecified edition |
| `n psx/Original title` | Prepare that anchor on another existing platform |
| `s` | Leave this row for later |
| `x` | Persistently exclude the output |
| `a` | Clear its saved decision and return to automatic discovery |
| `q` or end of input | Save progress and finish |

Decisions persist in `decisions.json` by output fingerprint. Use
`--review-all` to reconsider exclusions. A new original starts with a
title and provenance only. Enrich it separately.

Rerun discovery after changing inputs. For new source roots or a different
selection, copy the decisions into a new workspace. Preserve inconsistent
workspaces for diagnosis. Remove `.discovery-lock` only after verifying
that no helper is running.

## Native v2 catalogs

The helper preserves the source catalog schema. The links manifest still
uses `schema_version: 1`. Qualify an ambiguous release with `edition`.

```json
{
  "variant": {
    "key": "English translation",
    "kind": "translation",
    "edition": "ultimate",
    "based_on": "USA"
  }
}
```

V2 stores this as `based_on: {edition: ultimate, release: USA}`. Omit both
fields for a game-only link. Keep companions in the output. Use an empty
expected SHA-256 for an absent register.

Generated keys use the title or filename stem, then version, author and
language to resolve collisions. A digest suffix requires distinct comparable
hashes. The helper requires published or verified outputs even though
[v2 cards accept hints](catalog-v2.md#when-only-a-filename-is-known).

## Preview and stage

For a reviewed workspace use the third discovery command. For explicit
links use the following command. Omit `--rom-root` for published outputs
without local `inputs`.

```shell
prepare-variants --catalog "/catalog" --rom-root "/roms" --sources "/snapshots" --links "/work/links.json" --out "/work/variant-catalog" --report "/work/preview.json"
```

Review holds, errors and copy size. Add `--apply` with a fresh report path
and separate output directory. Errors block publication. Retain any failed
stage for diagnosis. Stop other writers during staging.

The output contains selected bundles, platform headers and source policies.
Packed inputs become loose files. Config, credentials and indexes stay
outside staging. `--media` accepts `artwork` (default), `none` or `all`.

### Optional local history

Add `--history` to preview and apply. Allow temporary space for the
largest selected platform. Each new platform records one transaction
in the **output** catalog. [Undo](catalog-backups.md#inspect-and-reverse-a-transaction)
removes that platform and leaves the receipt and policy. Redo or choose
a fresh output before staging again. Discovery and review have no journal.

## Verify export

```shell
rom-meta export --target es-de --platform nes --data-root "/work/variant-catalog" --rom-root "/roms/Nintendo - Nintendo Entertainment System" --out "/work/variant-export"
```

Inspect names, inherited media, provenance and launch paths before adding
`--apply`. Normal [reader limits](export-scenarios.md#es-de-input-coverage) apply.

## Advanced: prepare explicit published-DAT relationships

Use current document hashes and a DAT path relative to `--sources`.
For ZIPs select `dat.member` and pin the whole archive. Check the header
against the platform or `dat.source_platform`.

```json
{
  "schema_version": 1,
  "entries": [{
    "platform": "Sony - PlayStation",
    "game": "Original Game",
    "variant": {
      "key": "Name from the source",
      "title": "Translated Game",
      "kind": "translation",
      "languages": ["en"]
    },
    "dat": {"path": "ps1-ten.xml", "name": "Exact disk name from DAT"},
    "evidence": {
      "relationship": "reviewed",
      "links": [{"source": "Reviewed project mapping", "entry": "Translation record", "parent": "Original Game"}]
    },
    "expected_documents": {
      "game.yaml": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
      "fingerprints.yaml": "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
    }
  }]
}
```

The exact output name selects one file. Raw records need size and SHA-1.
Optical `disk` records use CHD combined SHA-1. Documentation, BIOS and
multi-ROM entries are excluded. Verify parentage separately.

### Structured published-output references

```json
{
  "published": {
    "format": "hackhash",
    "path": "hackhash-detailed.json",
    "record": "<generated SHA256 record identifier>"
  }
}
```

Keep generated `romhack-archive` and `hackhash` references. Staging
rechecks the record and bytes. Use either `dat` or `published` per entry.

## Advanced: collect relationships from local ROMs

Collection reads selected platforms' `translations/` directories.
Change that with `--subdir`. Source paths are relative to `--sources`.

```shell
prepare-variants --catalog "/catalog-snapshot" --rom-root "/roms" --sources "/snapshots" --ga "ga.dat" --rha "rha" --hackhash "hackhash-detailed.json" --platforms nes,snes,ngpc --collect-links "/work/links.json" --report "/work/source-preview.json"
```

Preview writes a report. Add `--apply` with a fresh report path to save
`links.json`. Only a unique official release with consistent source
evidence qualifies.

| Adapter | Relationship used |
| --- | --- |
| `--ga` | Gaming Alexandria Famicom DAT: the complete original name before a well-formed T-En label; a source naming assertion |
| `--rha` | Romhack Archive `database/platform/base-ROM/output-ROM/romhack.json` hierarchy, with modified hashes and structured patch credits |
| `--hackhash` | HackHash detailed JSON `machines[].details.baseRom`; strong published base hashes take precedence only when consistent with the source name |

## Relationship JSON

One entry describes one modified output. Several relative paths may
contain identical bytes. Pin the source card before staging. Replace
placeholder values in this example.

<details>
<summary>Complete links manifest</summary>

```json
{
  "schema_version": 1,
  "entries": [
    {
      "platform": "Nintendo - Nintendo Entertainment System",
      "game": "Example Quest",
      "variant": {
        "key": "English 1.0",
        "title": "Translated Quest",
        "kind": "translation",
        "based_on": "Example Quest (Japan)",
        "languages": ["en"],
        "group": "Example team",
        "version": "1.0"
      },
      "file": {
        "name": "Translated Quest.nes",
        "size": 123456,
        "sha1": "0123456789abcdef0123456789abcdef01234567"
      },
      "evidence": {
        "relationship": "source-release-name",
        "links": [
          {
            "source": "Prepared source snapshot",
            "entry": "Translation record",
            "parent": "Example Quest (Japan)"
          }
        ]
      },
      "expected_documents": {
        "game.yaml": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
        "fingerprints.yaml": "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
      },
      "inputs": [
        {
          "path": "Nintendo - Nintendo Entertainment System/translations/Renamed.zip",
          "member": "Renamed member.nes"
        }
      ]
    }
  ],
  "holds": [
    {"entry": "Unresolved record", "reason": "Exact base release unknown"}
  ]
}
```

</details>

Raw files and named ZIP members require positive size and SHA-1 or
SHA-256. All supplied hashes must agree. `size` and `mtime_ns` on an input
describe its container. Use the typed CHD identity for optical images.

Optional `snapshots` pin relative source paths and SHA-256. Staging checks
them before preparation and publication. Unknown fields and duplicate
JSON keys fail.

Choose the evidence that supports the link.

- `source-release-name`: the source names the parent. Optional
  `evidence.normalization` records explicit formatting handling. Provenance
  states that original ROM bytes are not proved by this name assertion.
- `source-base-hash`: a source link includes `base` with SHA1 and/or SHA256,
  optionally MD5/CRC32. Those hashes must agree with the exact official base
  release's fingerprint. This verifies the supplied source claim against the
  catalog; it does not read or reconstruct an unmodified ROM.
- `reviewed`: an explicit reviewed game or release relationship; preserve the
  decision's reference in its source link. Omit `based_on` for a game-only link.
