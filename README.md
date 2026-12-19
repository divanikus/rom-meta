# RomMeta

**Build one game catalog for ES-DE and LaunchBox.**
RomMeta matches your ROMs and disc images to games, then fills in missing
titles, descriptions, covers and videos. Your ROMs stay where they are.

[Download RomMeta](https://github.com/divanikus/rom-meta/releases/latest) · [Get started](#install) · [Upgrading from 0.4.0](docs/upgrade-to-v2.md)

![RomMeta showing a game card with artwork, metadata and alternate titles](docs/images/catalog-game-card.png)

## What you can do with RomMeta

Use LaunchBox on a PC and ES-DE on a handheld? Pick covers, correct
titles and edit descriptions once. Each device can have its own
preferences for language, region and artwork.

RomMeta stores your catalog in readable YAML files alongside your media.
Keep it locally or serve it over your network. Once the catalog is ready,
you can export **offline**.

| Destination | What RomMeta writes |
| --- | --- |
| ES-DE | Gamelists, artwork and videos for the games you have |
| LaunchBox | Game entries, additional versions and media |
| RomM | A separate, **highly experimental** importer updates games already scanned by RomM 5.4.1, 5.5.1 or 5.5.2 |

The built-in ES-DE and LaunchBox exporters preserve existing fields,
favorites and play history. Both support portable packages. IBM PC and
ScummVM are excluded from export.

**To get started**, bring a No-Intro or Redump DAT for one system.
You can fetch descriptions and artwork without an account. You'll need
your own ROMs when you export.

## Install

Choose the **rommeta** ZIP for Windows x64, Linux x64 or Linux ARM64.
Verify its SHA-256 against `SHA256SUMS` and extract it. One executable
includes the web interface, CLI and HTTP API.

From the extracted folder, create your catalog once with `init`.
The `serve` command runs the web interface on your computer.

**Windows PowerShell**

```powershell
.\rom-meta.exe init "$HOME\MyCatalog"
.\rom-meta.exe serve --data-root "$HOME\MyCatalog" --edit
```

**Linux**

```shell
chmod +x ./rom-meta
./rom-meta init "$HOME/MyCatalog"
./rom-meta serve --data-root "$HOME/MyCatalog" --edit
```

Open [localhost:8787](http://127.0.0.1:8787). Omit `--edit` for read-only
access. Keep the catalog separate from your ROMs and frontend folders.

## Manage your library in the browser

### Import a platform

A No-Intro or Redump DAT lists releases and file checksums. Choose
**Import your first DAT**, open the XML or ZIP and review the counts.
New platforms use catalog v2. Existing catalogs can stay on v1.

![DAT import plan with game, release and fingerprint counts](docs/images/0.4.0-import.jpg)

### Fetch descriptions, covers and videos

Select one or more platforms and choose **Fetch metadata**. LaunchBox
and OpenVGDB work without an account. Their first download can be large.
IGDB and ScreenScraper require credentials. Hasheous helps identify files
by hash. EmuMovies artwork and videos require FTP access.

![Metadata sources and download options for two selected platforms](docs/images/0.4.0-fetch.jpg)

### Decide which games belong together

Compare possible duplicates side by side in **Merge**. Review the proposed
card, keep unrelated games separate and apply your decisions as a batch.

![Two cards beside the proposed merge result and review progress](docs/images/0.4.0-merge.jpg)

### Edit games, editions and releases

*Mortal Kombat 3* and *Ultimate Mortal Kombat 3* can share a game card
and still have their own titles and covers. Each edition can have
regional releases, revisions and multi-disc sets. A translation can
point to its exact base release.

**Edit card** lets you correct individual fields. Switching tabs keeps
your draft. **Done** saves it and **Discard** cancels it.

![Editing a source description on a game card with Done and Discard controls](docs/images/0.4.0-edit.jpg)

Enable history before a merge or edit to undo and redo it later in
**Settings → Catalog history**.

## Export to a frontend

In **Operations → Add job → Export**, select the ROM folder and the
ES-DE data directory or LaunchBox installation on the server. Save a
profile to reuse your language, title and artwork preferences.

![Export profile with language, title and artwork preferences](docs/images/0.4.0-profile.jpg)

A checksum can identify a renamed ROM. For uncertain matches, pick the
right game or skip the file. The preview shows what will change.

![Reviewing suggested matches and selecting which files to include](docs/images/0.4.0-export-review.jpg)

Back up your destination and close the frontend before applying.
Catalog history covers recorded catalog changes only. It cannot undo
writes to a frontend.

## Other ways to use RomMeta

- **Other inputs.** Import MAME `listxml` with matching classifications
  or a ScummVM game list. Existing EmulationStation gamelists can enrich
  games already in the catalog.
- **Translations and hacks.** The separate [prepare-variants helper](docs/prepare-variants.md)
  links translated or modified versions to the original game.
- **Automation.** Use the [CLI](docs/cli-workflow.md) for batch jobs or query
  a running server at `/v1`. The interactive API reference is at `/docs`.

<details>
<summary>Preview an export from the command line</summary>

With `rom-meta` on your PATH, replace the example paths with your own.
Add `--apply` after reviewing the plan.

```shell
rom-meta export --target es-de --platform nes --data-root "/path/to/catalog" --rom-root "/path/to/roms/nes" --destination "/home/player/ES-DE"
rom-meta export --target launchbox --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --destination "D:\LaunchBox"
```

</details>

<details>
<summary>Build from source</summary>

Use the Go version in [go.mod](go.mod). On Windows use `-o bin/rom-meta.exe`.

```shell
git clone https://github.com/divanikus/rom-meta.git
cd rom-meta
go build -o bin/rom-meta ./cmd/rom-meta
```

</details>

RomMeta is pre-stable and distributed under the [MIT license](LICENSE).
It includes no ROMs, BIOS files, provider databases or downloaded artwork.
Third-party licenses and provider terms apply.

[Documentation](docs/README.md) · [Provider setup](docs/source-setup.md) · [Experimental RomM importer](docs/romm-import-guide.md) · [Contributing](CONTRIBUTING.md)
