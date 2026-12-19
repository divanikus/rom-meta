# Export and enrich a frontend

Use `rom-meta export` with [ES-DE](offline-export.md) or
[LaunchBox](launchbox-export.md). Pick one pair below. Inspect the preview,
back up the destination and close the frontend before applying.
The [browser](catalog-editing.md#export-on-the-server-machine) can run the
same workflow on the server.

```powershell
rom-meta export --target launchbox --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --destination "D:\LaunchBox"
rom-meta export --target launchbox --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --destination "D:\LaunchBox" --apply

rom-meta export --target es-de --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --destination "D:\ES-DE"
rom-meta export --target es-de --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --destination "D:\ES-DE" --apply
```

Choose the ES-DE **data directory** or the LaunchBox installation
containing `Data/Platforms`. The ROMs and catalog stay in place.

| Plan | Effect |
| --- | --- |
| `add` | Create a native entry |
| `enrich` | Fill gaps and add missing versions or media |
| `unchanged` | Keep the current entry |
| `conflict` | Resolve competing IDs or paths before applying |

Existing fields, media, favorites, play history and emulator choices survive.
Preview copies no media. Apply streams assets before writing XML. Completed
files can remain after a failure. There is no automatic backup or multi-file
rollback. Replan against the current destination before retrying.

## Common options and behavior

| Option | Both targets |
| --- | --- |
| `--target es-de` or `--target launchbox` | Select the native adapter |
| `--data-root <catalog>` or `--api <origin>` | Select metadata/media source |
| `--rom-root <directory>` | Existing launchable ROM inputs |
| `--platform <code/name/alias>` | One platform ROM directory |
| `--platforms nes,snes,psx` or `--all` | Same selectors across short or long platform folder names |
| `--destination <directory>` | Add games and enrich the installed frontend |
| `--profile <yaml>` | Shared selection priorities; adapter-specific preferences remain optional |
| `--match <text>`, `--limit <count>` | Bound the observed input selection; avoid partial disc sets |
| `--hash-roms` | Read complete CHD containers for explicit hash-based inspection instead of the normal header/catalog path |
| `--report <new.json>` | Optional new machine-readable destination plan |
| `--apply` | Apply; omission always means preview |
| `--out <new directory>` | Optional portable package instead of a destination update |
| `--package <existing directory>` | Optional prepared package as the source for a destination update |

Use a new private path for `--report`. Reports can include absolute paths.

## Saved profiles and destinations

[Save profiles and destinations in the browser](catalog-editing.md#export-on-the-server-machine).
Both use `config/export-profiles.yaml` and `config/export-destinations.yaml`.

```powershell
rom-meta export --data-root "D:\Catalog" --list-profiles
rom-meta export --data-root "D:\Catalog" --list-destinations
rom-meta export --data-root "D:\Catalog" --destination-name "Living room"
rom-meta export --data-root "D:\Catalog" --destination-name "Living room" --profile-name "Original artwork"
```

Select by case-insensitive name or stable ID. A destination supplies
frontend, paths, platform scope and policy. Explicit flags win.
Choose either `--profile-name` or `--profile`. `--target` selects the frontend even when a profile specifies another.
A saved destination uses
the latest linked profile. Check paths on the machine running the command.

## Local, API and batch sources

```shell
rom-meta export --target es-de --api "http://catalog-host:8787" --platforms nes,snes,psx --rom-root "/games/roms" --destination "/home/player/ES-DE"
rom-meta export --target es-de --api "http://catalog-host:8787" --platforms nes,snes,psx --rom-root "/games/roms" --destination "/home/player/ES-DE" --apply
```

Set `ROMMETA_API_TOKEN` if required. The client reads ROMs and sends
observations to the server. Select immediate [system folders](platform-selection.md)
with `--platforms` or `--all`. All selected systems share one plan.
An entirely empty or skipped batch fails without writing.

## CHD recognition and full-file checks

A CHD v5 scan reads its 124-byte header, size and modification time.
A matching container size can trigger selective full hashing. Use
`--hash-roms` for a full-container preview. Older servers without
`chd-header-v1` use full hashing.

Header evidence, container hashes and Redump tracks describe different
representations. None of these checks decompresses a CHD. Keep ROMs
unchanged between scan and apply. File stamps can miss edits that preserve
size and mtime. See [recognition](offline-export.md#recognition).

## Optional portable packages

Use `--out` for a new package directory or `--destination` for an
installation. Review package contents before installation.

```powershell
rom-meta export --target launchbox --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --out "D:\Exports\nes" --apply
rom-meta export --target launchbox --package "D:\Exports\nes" --destination "D:\LaunchBox"
rom-meta export --target launchbox --package "D:\Exports\nes" --destination "D:\LaunchBox" --apply
```

`--package` uses the recorded selection. Omit catalog, ROM and profile
arguments. Packages may contain private paths. ROMs must remain accessible.

## Native differences

- [ES-DE](offline-export.md) uses gamelists and launch-relative media paths.
- [LaunchBox](launchbox-export.md) groups versions by catalog game and
  edition and can generate disc playlists.
- [RomM](romm-import-guide.md) uses a separate experimental importer.
