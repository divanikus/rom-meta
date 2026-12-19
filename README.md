# RomMeta

RomMeta builds a local metadata catalog from DAT files, fetches artwork
and descriptions, and exports them to ES-DE or LaunchBox. Keep editions,
regional releases, disc sets and translations together in a
[portable YAML card](docs/upgrade-to-v2.md#how-to-read-a-card).

[Install](#install) · [Browser walkthrough](docs/web-walkthrough.md) · [CLI](docs/cli-workflow.md) · [Upgrade to v2](docs/upgrade-to-v2.md) · [0.5.0 notes](docs/releases/0.5.0.md)

![RomMeta web browser showing a game card with cover artwork, metadata and alternate titles](docs/images/catalog-game-card.png)

## Install

For the main CLI, choose a `rommeta-<version>-<os>-<arch>.zip` Windows **amd64**
or Linux **amd64/arm64** archive from
[Releases](https://github.com/divanikus/rom-meta/releases) and verify `SHA256SUMS`.
On Linux, run `chmod +x ./rom-meta`. Add the executable's directory to `PATH`.
Check installation with `rom-meta --version` and `rom-meta --help`.

For translations and hacks, download the separate
[prepare-variants helper](docs/prepare-variants.md). Prebuilt binaries need no Go.

<details>
<summary>Build from source</summary>

Use the Go version in [go.mod](go.mod). On Windows use `-o bin/rom-meta.exe`.

```shell
git clone https://github.com/divanikus/rom-meta.git
cd rom-meta
go build -o bin/rom-meta ./cmd/rom-meta
```

</details>

## Manage your library in the browser

```shell
rom-meta init "/path/to/catalog"
rom-meta serve --data-root "/path/to/catalog" --edit
```

Initialize once. Open http://127.0.0.1:8787 and select **Import your first DAT**.
Omit `--edit` for read-only access. Keep the catalog, ROMs and export folders
separate. If you have a prepared catalog, [skip to export](#export-to-a-frontend).

## Import, enrich and review

1. Import an XML DAT or ZIP and check platform and release counts. New platforms
   use v2. Refresh keeps the current schema.
2. [Connect providers](docs/source-setup.md) and fetch metadata before media.
3. Review duplicates in **Merge**. Enable [history](docs/catalog-backups.md#local-history)
   before applying changes you want to undo.

See the [illustrated walkthrough](docs/web-walkthrough.md) or
[CLI commands](docs/cli-workflow.md).

## Catalog inputs

- No-Intro and Redump XML DATs, loose or zipped
- [MAME listxml](docs/arcade-import.md) with matching classifications
- [ScummVM game list](docs/scummvm.md)
- [Existing gamelists](docs/gamelist-import.md) to enrich catalog releases

## Metadata and media sources

[Fetch](docs/fetch.md) metadata and artwork from LaunchBox, OpenVGDB,
IGDB or ScreenScraper. Hasheous resolves identities by hash. EmuMovies
supplies artwork and video. Provider terms apply.

## Export targets

[ES-DE](docs/offline-export.md) and [LaunchBox](docs/launchbox-export.md)
support local and API exports. Check [input coverage](docs/export-scenarios.md)
for each system. IBM PC and ScummVM are excluded.

The [RomM importer](docs/romm-import-guide.md) is **highly experimental**.
It runs separately on a matching server version and updates scanned games.
Review its plan carefully. Results may be incomplete or incorrect.

## Export to a frontend

Use **Operations → Add job → Export** or preview from the CLI.

```shell
rom-meta export --target es-de --platform nes --data-root "/path/to/catalog" --rom-root "/path/to/roms/nes" --destination "/home/player/ES-DE"
rom-meta export --target launchbox --platform nes --data-root "D:\Catalog" --rom-root "D:\ROMs\nes" --destination "D:\LaunchBox"
```

Check matches and destination changes. Close the frontend and repeat with
`--apply` to fill gaps. Back up the destination first. See
[profiles, remote catalogs and portable packages](docs/frontend-export.md).

## HTTP API

| Route | Purpose |
| --- | --- |
| `/api` | Endpoint index and browser API |
| `/v1/*` | Consumer lookup, export and assets |
| `/docs` | Interactive Swagger UI |
| `/openapi.json` | OpenAPI specification |

See the [API reference](docs/catalog-api.md) for authentication and limits.

## Boundaries

RomMeta is pre-stable. It supplies no ROMs, BIOS, provider databases or
downloaded artwork. A name match or CHD header cannot verify a dump or
guarantee that a game launches.

## Documentation and development

[Documentation index](docs/README.md) · [Contributing](CONTRIBUTING.md) · [Releases](https://github.com/divanikus/rom-meta/releases)

RomMeta code is licensed under [MIT](LICENSE). Third-party notices accompany
binary releases; vendored Swagger UI retains its own license and notices.
