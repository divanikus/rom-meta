# Export scenarios

## User paths

| Task | Guide |
| --- | --- |
| Update gamelists and media | [ES-DE](offline-export.md) |
| Group versions and create disc playlists | [LaunchBox](launchbox-export.md) |
| Use a profile, remote catalog or several systems | [Shared export](frontend-export.md) |
| Enrich games already scanned by RomM | [Experimental importer](romm-import-guide.md) |
| Build a consumer | [HTTP API](catalog-api.md) |

## Generic ROM-set coverage

Both native targets accept [generic ROM sets](romset-export.md).
IBM PC and ScummVM remain excluded. Check frontend and emulator support
separately.

## ES-DE input coverage

See [extensions and installation](offline-export.md#supported-launch-readers)
for specialized readers.

| Family / ES-DE IDs | Accepted launch input | Identity boundary |
| --- | --- | --- |
| Nine cartridge families: n64, nes, snes, gb, gbc, gba, gamegear, mastersystem, megadrive/genesis | Supported raw extensions; ZIP with exactly one supported payload, up to 512 MiB | All known hashes must agree; weaker exact normalized release/game names are reported separately; no byte-order/header conversion |
| 3do, psx, ps2, dreamcast, saturn, segacd, pcenginecd | Standalone CHD or ISO | CHD header evidence is not Redump/whole-container integrity; matching representation hashes or names have distinct confidence |
| psx, saturn, dreamcast | `<Game>.m3u/` directory with same-name inner playlist and relative CHD/ISO files | Every member must resolve uniquely to one catalog card; first member supplies metadata; members rechecked |
| ps3 | ISO; small `.ps3` serial descriptor | Descriptor needs explicit unique catalog title; no PSN serial authority or disc proof |
| xbox / xbox360 | ISO; Xbox also XISO | No decryption/conversion, firmware or emulator readiness check |
| arcade / mame | ZIP or 7z short set names | Exact saved MAME snapshot binding; no component, parent/BIOS/sample/CHD completeness or input-version proof |

## RomM example coverage

The [RomM adapter](../examples/romm-importer/README.md) needs the matching
native runtime, database handlers and Resources access. It can use exact
cartridge hashes, CHD header observations and complete catalog names.
Only hash evidence verifies matching bytes. Review skips, locks and media
before applying. Cover replacement and identity repair require explicit review.

## Automated tests

Synthetic tests cover [local export](https://github.com/divanikus/rom-meta/tree/main/internal/exporter/),
[network parity](https://github.com/divanikus/rom-meta/tree/main/internal/exportclient/)
and [RomM mapping](https://github.com/divanikus/rom-meta/tree/main/internal/romm/).
They cannot establish gameplay compatibility.
