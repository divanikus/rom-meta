# Generic ROM-set export

ES-DE and LaunchBox read platform headers and [registry names](platform-selection.md).
A new header can enable catalog export without a specialized reader.
IBM PC and ScummVM are excluded. MAME keeps snapshot bindings and PS3
keeps serial handling.

## Input evidence

| Representation | Common handling | Identity claim |
| --- | --- | --- |
| Ordinary binary ROM, including unfamiliar extensions | Stream hashes up to 512 MiB and search the selected catalog | Exact registered fingerprints when all checks agree; weaker names remain separate |
| ZIP with one ordinary payload up to 512 MiB | Inspect safe member names and hash the payload; ignore documentation sidecars | Payload evidence, never an inferred cross-platform match |
| Multi-file ZIP, disc/package archive, or larger ZIP payload | Keep the original archive as one set; no extraction | Complete unique catalog release/variant name plus file stat; unverified contents |
| Compressed optical images and large files, e.g. RVZ/WUX | Keep the existing file and record stat facts | Complete unique catalog name; no synthetic DAT hash |
| Installed-game layout or named multi-component directory | One input with a bounded sorted membership/stat snapshot | Complete directory/release name; no dump or dependency proof |
| Directory-style M3U with CHD/ISO members | Existing bounded relative playlist handler, shared across platforms | Every member must bind to the same game/edition; qualifiers and order survive |
| Saved MAME set | Existing snapshot-aware handler | Exact set name; no component completeness proof |

RomMeta checks ordinary subfolders, including translations. It skips
recognized sidecars and reports unresolved inputs. Keep region, revision
and derivative qualifiers. A game name cannot verify a payload.

## Exported library versus launch readiness

- **LaunchBox** groups versions by game and edition. Unprepared directories
  and archives get `[source set]` labels and no inherited emulator.
  Playable representations rank first.
- **ES-DE** uses folder entries for grouped sources. Configure a native
  or custom system matching the code and actual ROM paths.

RomMeta leaves ROMs in place. Apply checks membership and file stamps.
Edits preserving size and time can escape stat checks. Verify inputs
and configure emulators separately.

## Commands and API compatibility

```shell
rom-meta platforms list --data-root /catalog --rom-root /games/roms
rom-meta export --target launchbox --data-root /catalog --rom-root /games/roms --all --destination /LaunchBox
rom-meta export --target es-de --api http://catalog-host:8787 --rom-root /games/roms --all --destination /home/player/ES-DE
```

Preview is the default. Use `--limit` per platform for a bounded first inspection,
then review the full desired selection before `--apply`. Packages remain optional.

`GET /v1/platforms` advertises `export_mode: romset-v1`. A `kind: catalog`
observation retains `catalog-name` confidence. Update older servers to use
generic handling.
