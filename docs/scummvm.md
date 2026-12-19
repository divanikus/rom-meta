# ScummVM game cards and media

Build cards from official website data without DATs or game files.
[LaunchBox](launchbox-export.md#scummvm) additionally needs detected local
game folders.

## Prepare

Set PowerShell paths and initialize once. Online import needs public
HTTPS access to GitHub. Configure [sources](source-setup.md) separately.

```powershell
$RomMeta = "C:\Tools\RomMeta\rom-meta.exe"
$DataRoot = "D:\RomMetaData"

& $RomMeta init $DataRoot
& $RomMeta sources list --data-root $DataRoot
```

## Preview and create cards

```powershell
& $RomMeta scummvm import --data-root $DataRoot
& $RomMeta scummvm import --data-root $DataRoot --apply
```

The latest stable release determines compatibility. Enabled good,
excellent and bugged entries qualify. Broken, untested, disabled and
generic entries are excluded. `--engine scumm,sci` narrows the selection.
Pin `--release` and `--revision` for repeatable results.

New cards use v2. Refresh finds `scummvm.id`, preserves the existing schema,
titles, media and provider data, and updates official provenance and aliases.
Only title collisions need qualified folder names.

## GitHub API HTTP 403

RomMeta resolves `master` via public Git HTTPS ref discovery, with GitHub REST as
fallback. Anonymous REST quota may return 403. If both fail, use
`--revision <full-commit-sha>` or a previously applied snapshot with `--offline`.
Raw files must still be accessible and come from one pinned commit; failures
never silently switch to a moving branch or stale cache.

## Collect metadata, artwork and video

```powershell
& $RomMeta fetch --data-root $DataRoot --platform scummvm
& $RomMeta fetch --data-root $DataRoot --platform scummvm --apply
```

Use `--type` to separate metadata, artwork and video. See [provider selection](fetch.md).
Normal retries skip completed work.

## Rename folders created by the first importer

```powershell
& $RomMeta scummvm rename-folders --data-root $DataRoot --details
& $RomMeta scummvm rename-folders --data-root $DataRoot --apply
```

Stop writers first. Apply moves complete loose or packed bundles and
records the mapping under `.rommeta/runs/`. Custom names stay intact.
Occupied destinations and broken references block moves. Check external
paths and old history records separately. Repeat to resume.

## Check and browse

```powershell
& $RomMeta validate $DataRoot
& $RomMeta catalog status --data-root $DataRoot --platform scummvm --details
& $RomMeta sources coverage --data-root $DataRoot --platform scummvm --details
& $RomMeta serve --data-root $DataRoot
```

## Repeat, update and work offline

Online apply caches the source files and checksums from one commit.
Offline import requires a matching snapshot.

```powershell
& $RomMeta scummvm import --data-root $DataRoot --offline
& $RomMeta scummvm import --data-root $DataRoot --offline --apply
```

Alternatively, import a local list.

```powershell
& $RomMeta scummvm import --data-root $DataRoot --scummvm "<path-to-scummvm.exe>"
& $RomMeta scummvm import --data-root $DataRoot --list-file "<snapshot>\games.txt" --version "<recorded version>"
```

The executable uses `--version`/`--list-games`; saved lists need `--version` and
accept UTF-8 or BOM-marked UTF-16. Local modes do not use website support filtering
and cannot combine with official `--release`, `--revision`, `--offline`. DAT/JSON
are not game-list inputs. Preview before `--apply`.

Stop other writers before apply. Input/card conflicts preflight; files replace
atomically, but filesystem failure may leave a partial import. Repeat to resume.
Media folders are never copied/replaced.

## Scope and verification

Website compatibility covers the selected release only. Local lists
bypass those filters.

- [Official website data](https://github.com/scummvm/scummvm-web/tree/master/data/en)
- [ScummVM command line](https://docs.scummvm.org/en/latest/advanced_topics/command_line.html)
- [LaunchBox ScummVM](https://gamesdb.launchbox-app.com/platforms/games/143-scummvm)
- [ScreenScraper ScummVM](https://www.screenscraper.fr/systemeinfos.php?plateforme=123)
- [EmuMovies ScummVM videos](https://emumovies.com/files/file/1380-scummvm-video-snaps-pack/)
