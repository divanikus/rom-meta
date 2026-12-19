# ES-DE export

Generate ES-DE gamelists and media for existing ROMs.
[Shared options](frontend-export.md) · [Reader list](#supported-launch-readers) · [Profiles](#selection-profile)

## Quick start: existing ES-DE ROMs

```shell
rom-meta export --target es-de --platform nes --data-root "/path/to/catalog" --rom-root "/games/roms/nes" --destination "/home/player/ES-DE"
rom-meta export --target es-de --platform nes --data-root "/path/to/catalog" --rom-root "/games/roms/nes" --destination "/home/player/ES-DE" --apply
```

Check matches and native changes before the second command. Close ES-DE.
An update fills empty fields and missing media, keeping existing owner
values, play counts, emulator overrides and unrelated entries. Back up
the destination first.

`--destination` identifies ES-DE's data directory, normally containing `settings`,
`gamelists` and `downloaded_media`. The media path is read from modern
`settings/es_settings.xml` or legacy `es_settings.xml`; absent/empty MediaDirectory
uses `<destination>/downloaded_media`. Use `--media-root <directory>` for an
explicit external media location or unresolved media-path variables. Settings
are not changed. ROMDirectory and selected custom-system paths, when configured,
must agree with `--rom-root`; unresolved ROM path variables and legacy gamelists
beside ROMs are rejected. See the [official directory/settings guide](https://gitlab.com/es-de/emulationstation-de/-/blob/master/USERGUIDE.md#installation-and-first-startup).

## Export an ES-DE ROM root

```shell
rom-meta export --target es-de --data-root <catalog-root> --rom-root <ES-DE-ROM-root> --all --profile <profile.yaml> --out <new-output-directory>
rom-meta export --target es-de --data-root <catalog-root> --rom-root <ES-DE-ROM-root> --all --profile <profile.yaml> --out <new-output-directory> --apply
```

Use `--all` for immediate system folders, `--platforms` for a selection.
See [folder discovery](platform-selection.md).

## Export from a remote catalog

Start [the API](catalog-api.md#optional-access-protection) on the catalog
host. Use `--api` on the ROM client. Only observations and profile data
go to the server. See [remote commands](frontend-export.md#local-api-and-batch-sources).

### Optional package review or transport

Use `--out <new-directory>` to prepare a package. Merge it via the
destination adapter to preserve existing gamelist entries.

```shell
rom-meta export --target es-de --package "/exports/nes" --destination "/home/player/ES-DE"
rom-meta export --target es-de --package "/exports/nes" --destination "/home/player/ES-DE" --apply
```

## Package and installation

Output contains `gamelists/<system>/gamelist.xml` and `downloaded_media/<system>/`,
with media paths based on original ROM names/subdirectories. Batch root
`preview.html`, `manifest.json` and `report.txt` summarize systems/skips; detailed
sidecars and installation notes live in `reports/<system>/`. Single-system exports
keep sidecars at the root. Preview media links are relative.

Launch paths remain relative. Never publish private reports or licensed media.

## Supported launch readers

These specialized readers supplement [generic ROM sets](romset-export.md).

| ES-DE folders | Inputs |
| --- | --- |
| n64 | .z64, .v64, .n64 |
| nes | .nes, .unf, .unif |
| snes | .sfc, .smc, .bin |
| gb | .gb, .dmg, .sgb, .gbx |
| gbc | .gbc, .cgb, .gb, .gbx |
| gba | .gba, .agb, .bin |
| gamegear / mastersystem | .gg / .sms, .bin, .rom |
| megadrive / genesis | .md, .gen, .bin, .smd |
| 3do, psx, ps2, dreamcast, saturn, segacd, pcenginecd | standalone .chd, .iso |
| psx, saturn, dreamcast | directory-style .m3u with same-name inner playlist and relative CHD/ISO members |
| ps3 | .iso, small .ps3 serial descriptors (explicit title binding only) |
| xbox / xbox360 | .iso; Xbox also .xiso |
| arcade / mame | .zip, .7z set-name projection through saved MAME bindings |

Cartridge raw files and single-payload ZIPs have a 512 MiB payload limit.
Standalone disc/arcade containers stream without that limit. Byte-order/header
conversion, image decryption, XISO conversion, firmware and emulator checks are
not implemented. Disc archives, CUE/GDI and loose M3U are unsupported.

Loose CHD/ISO files remain separate launches. PSX/Saturn/Dreamcast directory M3U
requires relative regular members bound uniquely to one card, and revalidates all
members. Metadata/media uses the first member without inventing an edition.
PS3 serial content is not a disc fingerprint or PSN authority. For frontend names
and wider emulator-dependent formats, see the official
[ES-DE Windows system configuration](https://gitlab.com/es-de/emulationstation-de/-/blob/master/resources/systems/windows/es_systems.xml).

## Recognition

Ordinary readers try size/SHA1/SHA256 first, then normalized authority/release/file
names and explicit titles/aliases. Every stored fingerprint hash must agree.
Normalization ignores case/spacing/punctuation, retaining qualifier contents.
Multiple candidates or conflicting archive/member names stay ambiguous; no fuzzy
or provider-title inference occurs.

| `matched_by` | Evidence |
| --- | --- |
| `hash` | Byte identity for the stated representation |
| `name` | Weaker release-name match |
| `game-name` | Game known; exact release unknown |

A game-only binding can select metadata without proving a release.
Keep unresolved inputs under review. [CHD checks](frontend-export.md#chd-recognition-and-full-file-checks)
distinguish headers from complete container hashes. MAME requires the
saved snapshot and exact short name. If several snapshots match, pass
`--arcade-snapshot <id>`. A name match cannot verify set completeness.

## Add-on inventory

[Independent add-ons](catalog-v2.md#separately-distributed-add-ons)
appear in reports only. Keep them out of the base game's playlist.

## Optional disc coverage

`disc_coverage.present` follows the input. `missing` lists absent slots
in catalog order. Missing optional extras leave the main game eligible.
A bonus alone cannot select a game. Supply all required positions in one
playlist, with the extras you want. Every listed path must exist.
Single-image sets need unique payload or CHD header evidence.

## Prepared translations

[Prepared variants](catalog-variants.md) keep their own names, language
and file evidence. A suggested game for an unknown translation requires
confirmation and cannot verify its patch version.

## Display names

```yaml
titles:
  mode: regional
  labels: keep
  variants: auto
```

| Setting | Values | Behavior |
| --- | --- | --- |
| `mode` | `regional` (default) | Title from metadata source priorities, falling back to the edition-local title. Keep ordinary edition disambiguation. |
| `mode` | `release` | Full authority name or release key; MAME uses the full human set description. |
| `mode` | `filename` | Input launch filename without extension. |
| `labels` | `keep` (default), `drop` | Preserve/remove balanced `[...]` blocks without interpreting contents. |
| `variants` | `auto` (default) | For several inputs of one game, add differing regions; then revision/language for remaining equal names; then filename/relative path for unresolved collisions. |
| `variants` | `none` | No automatic disambiguation; duplicate names allowed. |
| `variants` | `release`, `filename` | Use full release names or filename stems for all members of multi-input game groups. |

One `Probotector (Europe) (En,Fr).nes` becomes `Probotector`. Select Contra/Gryzor
editions from the same card too, and names become `Contra (USA)`,
`Probotector (Europe)`, `Gryzor (Japan)`. `[T+Rus]` remains unchanged. For literal
filename names everywhere, use `mode: filename`, `variants: none`.

Regional titles follow `selection.fields.title`, then release metadata.
MAME falls back to set descriptions. Translation and hack titles stay
independent. Display choices leave bindings and launch paths intact.

## Selection profile

Start with [the library profile](../examples/export-es-de-library.yaml) or
[smaller example](../examples/export-n64-es-de.yaml); pass `--profile <yaml>`.
Schema 1 rejects unknown keys. Relative paths use the working directory. Defaults:
English descriptions and `priority.metadata/artwork/video` from `config/sources.yaml`,
or conventional priorities without config. Secrets are not read.

| Policy | Selection |
| --- | --- |
| Descriptions | Rank language or source first. Default `scope: game` prefers the exact release, shared text, then siblings. Use `scope: release` to restrict. |
| Other fields | Local overrides win. Rank sources per field. |
| Media | Default roles are cover, screenshot, logo and video. An explicit map selects only its roles. `media: {}` disables all. |
| Media scope | `release` permits release and shared files. `game` also permits registered siblings. Exclude `_fold` and arbitrary subfolders. |
| Regions | Match release, world, then unspecified. `*` permits others. Add `region-preference` after `region` to break ties. |
| Artwork | Rank `variant` explicitly, e.g. `variants: [original, unknown, reconstructed, fanart]`. Unlabelled files are unknown. [Cover style](cover-refresh.md) is independent. |

To label older LaunchBox art from saved candidate order, stop other
writers and inspect the rename plan.

```powershell
rom-meta catalog media-names --data-root '<library>' --source launchbox --platform psx --details
rom-meta catalog media-names --data-root '<library>' --source launchbox --platform psx --details --apply
```

Keep the detailed mapping and update exact path pins. Ambiguous files
stay unchanged. The command cannot authenticate manually replaced files.

## Reviewed descriptions

With `scope: release`, name a donor on the same card for missing
descriptions. Profiles targeting v2 should qualify release keys with
`edition`. The example uses v1.

~~~yaml
description_fallbacks:
  - game: platforms/Nintendo - Nintendo 64/Example
    release: Example (USA) (Rev 1)
    from_release: Example (USA)
~~~

Language and source rules still apply. Review `selection=reviewed-fallback`
and `from_release`. Missing eligible text or stale donors fail.

## Reviewed artwork files

A release can pin a file from the same card. Here is a legacy example.

~~~yaml
media_overrides:
  - game: platforms/Nintendo - Nintendo 64/Example
    release: Example (USA)
    role: cover
    path: media/Example (Europe)/box-front.europe.launchbox.png
~~~

Use game-relative paths and include `edition` for v2. Overrides affect
one role and release. Empty, external, missing, symlinked and unsupported
files fail. The manifest records `selection=override` and SHA-256.
