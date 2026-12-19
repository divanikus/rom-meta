# LaunchBox export

LaunchBox groups matched inputs by catalog game and, when present,
edition. Regional releases, revisions and prepared variants appear as
**Additional Versions**. The primary version supplies fields and artwork.

## Export and enrich the installation

On the Windows client use the [example profile](../examples/export-launchbox.yaml)
or omit `--profile` for defaults. Review the first plan and close LaunchBox
before applying.

```powershell
rom-meta export --target launchbox --platform n64 --data-root "D:\Catalog" --rom-root "D:\Games\n64" --profile "D:\Profiles\launchbox.yaml" --destination "D:\LaunchBox"
rom-meta export --target launchbox --platform n64 --data-root "D:\Catalog" --rom-root "D:\Games\n64" --profile "D:\Profiles\launchbox.yaml" --destination "D:\LaunchBox" --apply
```

Rank available versions with these optional preferences.

```yaml
launchbox:
  kinds: [original, translation, hack]
  regions: [USA, Europe, Japan]
  languages: [ru, en, ja]
```

Put `translation` first to prioritize translations. Unlisted values
follow listed ones. Ties use the complete edition description and path.
Version labels keep the filename and extension. Identical names gain
stable numbers. New versions use `AdditionalApplication` with
`Section=Version`. Each keeps its own ID, launch path and emulator.

## Network and batch export

```powershell
rom-meta export --target launchbox --api "http://catalog-host:8787" --platforms nes,snes,psx --rom-root "D:\Games" --profile "D:\Profiles\launchbox.yaml" --destination "D:\LaunchBox" --apply
```

See [batch selection](platform-selection.md) and
[API export](frontend-export.md#local-api-and-batch-sources).

## Cartridges and multiple discs

Cartridge readers accept supported raw files and single-payload ZIPs. Disc readers
retain the [shared input limits](export-scenarios.md#es-de-input-coverage).

A directory-style M3U counts as one playable version.

```text
Game (USA).m3u/
  Game (USA).m3u
  Game (USA) (Disc 1).chd
  Game (USA) (Disc 2).chd
```

The inner playlist supplies the order. Every member must match the same
game and compatible edition. Each regional playlist is a separate version.

For loose CHD/ISO files, matching stems with one Disc/Disk token and
consecutive positions 1..N (2–32, decimal or canonical Roman) can produce
an M3U with absolute paths. All other qualifiers and totals must agree.
Check completeness before applying. Gaps and duplicates stay separate.
Prepared modified sets need a supplied playlist.

Flat M3U, CUE/BIN, GDI and PBP lack dedicated launch support.
Check disc swapping, saves, core and BIOS in the emulator.

## Optional package layout

| Package path | Purpose |
| --- | --- |
| `Data/Platforms/<platform>.xml` | Game cards and all native versions |
| `Images/<platform>/<image type>/<card UUID>-01.<ext>` | Primary-version native artwork |
| `Videos/<platform>/<card UUID>-01.<ext>` | Primary video, linked by VideoPath |
| `Manuals/<platform>/<card UUID>-01.pdf` | Primary manual, linked by ManualPath |
| `Playlists/<platform>/<version UUID>.m3u` | Generated edition-specific disc launch |
| `VersionMedia/<platform>/<input UUID>/<role>.<ext>` | Alternate selected media for review |
| Reports, preview and manifest | Grouping, inputs, evidence and installation notes |

The profile maps each image role to a native folder.

| Profile role | LaunchBox image type |
| --- | --- |
| `cover`, `back-cover`, `box-3d`, `box-spine` | Box - Front, Box - Back, Box - 3D, Box - Spine |
| `cart-front`, `cart-back`, `cart-3d` | Cart - Front, Cart - Back, Cart - 3D |
| `disc` | Disc |
| `screenshot`, `title-screen` | Screenshot - Gameplay, Screenshot - Game Title |
| `logo`, `fanart`, `banner`, `icon` | Clear Logo, Fanart - Background, Banner, Icon |

Enable a role with `selection.media.<role>: {}`. The default selects
cover, screenshot, logo and video. Alternate version media stays outside
the native image scan.

## Merge into the installed library

Direct export already performs this step. For an existing package, preview first.

```powershell
rom-meta export --target launchbox --package "D:\Exports\library-check" --destination "D:\LaunchBox"
rom-meta export --target launchbox --package "D:\Exports\library-check" --destination "D:\LaunchBox" --apply
```

- **Identity.** Native IDs, launch paths and ordered absolute playlist
  members can identify an existing card. Titles cannot. Update moved paths
  in LaunchBox when an adopted custom ID would otherwise be unrecognizable.
- **Preservation.** Fill empty fields, year-0001 dates and zero player
  counts. Keep existing labels, launch choices, emulator settings, custom
  fields and statistics. New versions inherit an assigned main emulator.
  New cards start unassigned.
- **Media.** Keep existing native files and links. Custom media directory
  overrides are unsupported. Generated playlists go into `Playlists` only
  when needed. Equivalent existing playlists retain their save identity.
- **Conflicts.** Multiple possible cards or conflicting IDs block the merge.
  Check `consolidated_cards` for automatic consolidation of unchanged empty
  RomMeta placeholders with matching generated ID, path and association.
  Playlist references follow the retained ID.

Follow the [shared write and recovery rules](frontend-export.md).

## ScummVM

[ScummVM cards/media](scummvm.md) remain metadata preparation. Launch export needs
real folders, detection and reviewed bindings. The retired built-in integration
is not used. See the
[official guide](https://feedback.launchbox-app.com/en/help/articles/7897312-importing-and-managing-scummvm-games).
