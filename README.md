# RomMeta

**RomMeta helps you build and maintain a local metadata library for your ROM collection.** Import release lists from DAT files, collect descriptions, artwork and videos from multiple sources, and make your own corrections. You can reuse the same catalog for offline exports to ES-DE and LaunchBox.

[Download](https://github.com/divanikus/rom-meta/releases/latest) · [Get started](#install) · [Import](#import-with-the-cli-or-web-ui) · [Export](#export-to-es-de-or-launchbox) · [Documentation](docs/README.md)

![RomMeta showing a game card with artwork, metadata and alternate titles](docs/images/catalog-game-card.png)

A single game card can hold *Mortal Kombat 3* and *Ultimate Mortal Kombat 3* as separate editions, each with its own cover and releases. Regional titles stay with their releases, so you can see *Contra III* for the US cartridge and *Contra Spirits* for the Japanese one.

Edit the catalog in your browser, automate updates with the CLI or share it over your network through the [HTTP API](docs/catalog-api.md). Game cards live in readable YAML files alongside the media. Your ROMs stay where they are.

## Catalog inputs

A DAT file lists known releases and their checksums. You can build a catalog from it now and point RomMeta at your ROMs when you export.

| Input | What it adds to the catalog |
| --- | --- |
| No-Intro DAT (XML or ZIP) | ROM names, regions, revisions and checksums |
| Redump DAT (XML or ZIP) | Disc releases, multi-disc sets and file checksums |
| [MAME](docs/arcade-import.md) | Arcade sets, components and parent/clone relationships from `listxml` and matching classifications |
| [ScummVM](docs/scummvm.md) | Game cards from the official game list |
| [ES-DE / EmulationStation gamelists](docs/gamelist-import.md) | Descriptions and media for existing releases from XML or ZIP imports |

## Metadata and media sources

| Provider | What you can fetch | What you need |
| --- | --- | --- |
| LaunchBox | Metadata and artwork | No account |
| OpenVGDB | Metadata and artwork | No account |
| Hasheous | Metadata matched by hash | ROM checksums or MAME component data |
| IGDB | Metadata and artwork | Twitch app credentials |
| ScreenScraper | Metadata and artwork | Account and developer credentials |
| EmuMovies | Artwork and videos | Account with FTP access |

[Choose your providers](docs/source-setup.md) and set the [order to try them](docs/fetch.md). LaunchBox and OpenVGDB can download a full database on first use.

## Export targets

| Target | Integration | What RomMeta adds |
| --- | --- | --- |
| [ES-DE](docs/offline-export.md) | Built in | Gamelist entries, missing fields, artwork and videos |
| [LaunchBox](docs/launchbox-export.md) | Built in | Game entries, additional versions, missing fields and media |
| [RomM](docs/romm-import-guide.md) | **Experimental** server importer for 5.4.1, 5.5.1 and 5.5.2 | Metadata and media for games RomM has already scanned |

ES-DE and LaunchBox exports preserve existing fields, favorites and play history. Both can write directly to a library or create a [portable package](docs/frontend-export.md). Built-in export excludes IBM PC and ScummVM.

## Install

Download the **rommeta** ZIP for Windows x64, Linux x64 or Linux ARM64 from [Releases](https://github.com/divanikus/rom-meta/releases/latest). Verify its SHA-256 against `SHA256SUMS` and extract it. On Linux, run `chmod +x ./rom-meta`.

The same executable runs the CLI and the web interface. The examples assume `rom-meta` is on your `PATH`. From the extracted folder, use `.\rom-meta.exe` in PowerShell or `./rom-meta` on Linux.

## Import with the CLI or web UI

Create a catalog once, in a folder separate from your ROMs and frontend. Replace the example paths with your own.

```shell
rom-meta init "$HOME/MyCatalog"
```

Import a No-Intro or Redump DAT using either method below. You can switch between the two at any time. New platforms use [schema v2](docs/catalog-v2.md). [Migration](docs/upgrade-to-v2.md) is optional for existing platforms.

### Command line

This example imports a Game Gear DAT and fetches metadata for up to ten games from LaunchBox. Review each preview before running the line with `--apply`.

```shell
rom-meta dat import "gamegear.dat" --data-root "$HOME/MyCatalog"
rom-meta dat import "gamegear.dat" --data-root "$HOME/MyCatalog" --apply

rom-meta fetch --data-root "$HOME/MyCatalog" --platform gamegear --source launchbox --type metadata --limit 10
rom-meta fetch --data-root "$HOME/MyCatalog" --platform gamegear --source launchbox --type metadata --limit 10 --apply
```

Remove `--limit 10` to continue with the rest of the platform. The [CLI guide](docs/cli-workflow.md) covers duplicate review and validation.

### Web interface

```shell
rom-meta serve --data-root "$HOME/MyCatalog" --edit
```

Open [localhost:8787](http://127.0.0.1:8787), select **Import your first DAT** and choose a DAT or ZIP. Check the game and release counts, then select **Import into library**. For read-only browsing, start the server without `--edit`.

![DAT import plan with game, release and fingerprint counts](docs/images/0.4.0-import.jpg)

Choose **Fetch metadata** for one or more platforms. Select your providers and media types, then review the tasks before starting the job.

![Metadata sources and download options for two selected platforms](docs/images/0.4.0-fetch.jpg)

Use **Merge** to compare possible duplicates side by side. Review the proposed card, keep unrelated games separate and apply your decisions together.

![Two cards beside the proposed merge result and review progress](docs/images/0.4.0-merge.jpg)

Open **Edit card** to correct a title or description. Switching tabs keeps your draft. **Done** saves it and **Discard** cancels it. Enable [catalog history](docs/catalog-backups.md#local-history) before editing or merging to undo and redo those changes later.

![Editing a source description on a game card with Done and Discard controls](docs/images/0.4.0-edit.jpg)

## Export to ES-DE or LaunchBox

In **Operations → Add job → Export**, choose your ROM folder and the ES-DE data directory or LaunchBox installation on the machine running RomMeta. Save each device’s language, region and artwork preferences as a profile.

![Export profile with language, title and artwork preferences](docs/images/0.4.0-profile.jpg)

Choose **Prepare export plan** to see which games will change. Confirm suggested matches, pick a different release or skip uncertain files.

![Reviewing suggested matches and selecting which files to include](docs/images/0.4.0-export-review.jpg)

To preview an export from the CLI, run the command for your frontend.

```shell
rom-meta export --target es-de --platform gamegear --data-root "$HOME/MyCatalog" --rom-root "/path/to/roms/gamegear" --destination "/home/player/ES-DE"
rom-meta export --target launchbox --platform gamegear --data-root "$HOME/MyCatalog" --rom-root "D:\ROMs\gamegear" --destination "D:\LaunchBox"
```

Back up the destination and close the frontend before choosing **Apply export** or repeating the command with `--apply`. Catalog history cannot undo writes to a frontend.

## Build from source

You'll need Git and Go 1.26.3 or later. These commands build both programs in `bin/` on Windows and Linux.

```shell
git clone https://github.com/divanikus/rom-meta.git
cd rom-meta
go build -o ./bin/ ./cmd/rom-meta ./scripts/prepare-variants
```

The optional [`prepare-variants`](docs/prepare-variants.md) tool links translations and hacks to their original games.

---

[Contributing](CONTRIBUTING.md) · [Report an issue](https://github.com/divanikus/rom-meta/issues) · [MIT license](LICENSE)

RomMeta is pre-stable. It includes no ROMs, BIOS files, provider databases or downloaded artwork. Third-party licenses and provider terms apply.
