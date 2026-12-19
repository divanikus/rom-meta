# RomMeta

**Build one game catalog for ES-DE and LaunchBox.** RomMeta matches ROMs and disc images by checksum and fills in missing titles, descriptions, covers and videos. Your ROMs stay where they are.

[Download](https://github.com/divanikus/rom-meta/releases/latest) · [Quick start](#quick-start) · [Screenshots](#screenshots) · [Build from source](#build-from-source) · [Documentation](#documentation)

![RomMeta showing a game card with artwork, metadata and alternate titles](docs/images/catalog-game-card.png)

## Features

- **Reuse your work.** Pick artwork and correct titles once. Use different language and region preferences for a LaunchBox PC and an ES-DE handheld.
- **Organize editions and releases.** *Mortal Kombat 3* and *Ultimate Mortal Kombat 3* can share a card while keeping their own titles and covers. Track revisions, regional releases, multi-disc sets, translations and hacks.
- **Review changes.** Compare duplicate cards side by side. Enable catalog history before a merge or edit to undo and redo it later.
- **Export offline.** Keep the catalog in readable YAML files alongside your media. Once prepared, it works locally without contacting providers again. You can also serve it over your network.

## Compatibility

| Input or destination | Support |
| --- | --- |
| No-Intro and Redump | Import XML DATs and ZIPs with release names and checksums |
| MAME and ScummVM | Import MAME `listxml` with matching classifications or a ScummVM game list |
| EmulationStation | Enrich an existing catalog from gamelists and their media |
| ES-DE | Create or update gamelists, artwork and videos |
| LaunchBox | Add games, missing fields, additional versions and media |
| RomM | Update scanned games through a separate [experimental importer](docs/romm-import-guide.md) for 5.4.1, 5.5.1 or 5.5.2 |

The built-in ES-DE and LaunchBox exporters preserve existing fields, favorites and play history. Both support portable packages. IBM PC and ScummVM are excluded from built-in export.

## Install

Download the **rommeta** ZIP for Windows x64, Linux x64 or Linux ARM64 from [Releases](https://github.com/divanikus/rom-meta/releases/latest). Compare its SHA-256 with the entry in `SHA256SUMS`, then extract it.

The main executable includes the web interface, CLI and HTTP API. The optional **prepare-variants** helper links translations and hacks to their original games.

## Build from source

You'll need Git and Go 1.26.3 or later. These commands build both programs in `bin/` on Windows and Linux.

```shell
git clone https://github.com/divanikus/rom-meta.git
cd rom-meta
go build -o ./bin/ ./cmd/rom-meta ./scripts/prepare-variants
```

## Quick start

Start with a No-Intro or Redump DAT for one system. You can build the catalog before you have ROMs on this computer. You'll need your own game files for export.

Run the commands below from the extracted folder or `bin/`. Use `init` once to create the catalog. On subsequent starts, run only `serve`.

### Windows PowerShell

```powershell
.\rom-meta.exe init "$HOME\MyCatalog"
.\rom-meta.exe serve --data-root "$HOME\MyCatalog" --edit
```

### Linux

```shell
chmod +x ./rom-meta
./rom-meta init "$HOME/MyCatalog"
./rom-meta serve --data-root "$HOME/MyCatalog" --edit
```

Open [localhost:8787](http://127.0.0.1:8787) and select **Import your first DAT**. Omit `--edit` for read-only access. Keep the catalog, ROMs and frontend folders separate.

New platforms use catalog v2. Existing platforms can stay on v1 or [migrate individually](docs/upgrade-to-v2.md).

## Screenshots

### Import a platform

Open a DAT or ZIP and check how many games, releases and files RomMeta found before importing.

![DAT import plan with game, release and fingerprint counts](docs/images/0.4.0-import.jpg)

### Fetch metadata and media

Select one or more platforms. LaunchBox and OpenVGDB work without an account. Their initial downloads can be large. IGDB and ScreenScraper require credentials. Hasheous identifies games by hash. EmuMovies provides artwork and video with FTP access.

![Metadata sources and download options for two selected platforms](docs/images/0.4.0-fetch.jpg)

### Review duplicates

Compare cards with the proposed result in **Merge**. Keep unrelated games separate and apply your decisions as a batch.

![Two cards beside the proposed merge result and review progress](docs/images/0.4.0-merge.jpg)

### Edit a game

Switching tabs keeps your draft. **Done** saves the changes and **Discard** cancels them. Recorded edits appear in **Settings → Catalog history**.

![Editing a source description on a game card with Done and Discard controls](docs/images/0.4.0-edit.jpg)

### Choose export settings

In **Operations → Add job → Export**, select the ROM folder and the ES-DE data directory or LaunchBox installation on the machine running RomMeta. Save your preferences as a profile.

![Export profile with language, title and artwork preferences](docs/images/0.4.0-profile.jpg)

### Preview the export

Check suggested matches and skip uncertain files. Back up your destination and close the frontend before applying. Catalog history cannot undo frontend writes.

![Reviewing suggested matches and selecting which files to include](docs/images/0.4.0-export-review.jpg)

## Command line

With `rom-meta` on your PATH, you can preview an export from a prepared catalog. Replace the example paths with your own and add `--apply` after reviewing the plan.

```shell
rom-meta export --target es-de --platform nes --data-root "/path/to/catalog" --rom-root "/path/to/roms/nes" --destination "/home/player/ES-DE"
rom-meta export --target launchbox --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --destination "D:\LaunchBox"
```

## Documentation

The [user guide](docs/README.md) covers provider setup, catalog management, translations and export. A running server offers catalog lookups under `/v1` and interactive API documentation at `/docs`.

## Contributing

[Report a bug](https://github.com/divanikus/rom-meta/issues) with your RomMeta version, operating system and steps to reproduce it. Use sample data and leave out credentials. See [Contributing](CONTRIBUTING.md) for build and test instructions.

## License

RomMeta is pre-stable and distributed under the [MIT license](LICENSE). It includes no ROMs, BIOS files, provider databases or downloaded artwork. Third-party licenses and provider terms apply.
