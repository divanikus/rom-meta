# Automatic fetch source selection

[Configure sources](source-setup.md), then use the [CLI](cli-workflow.md#2-enrich-metadata-then-inspect-coverage)
or [browser](catalog-editing.md#fetch-metadata). On v2, `--edition` selects
one exact key on one platform.

Without `--source`, RomMeta follows `fetch.metadata`, `fetch.artwork` and
`fetch.video` in `config/sources.yaml`. Restrict passes with `--type`.
A legacy `enabled` flag does not change these lists.

```shell
rom-meta fetch --data-root ./trial --platform scummvm
rom-meta fetch --data-root ./trial --platform scummvm --apply
```

Provider platform lists, snapshots or directory names determine support.
An explicit mapping takes precedence over a unique normalized alias.
Unknown or ambiguous systems skip without game searches. An applied
search with no accepted result saves `not_found`. Hasheous needs usable
hashes. Previously saved artwork URLs can be reused.

## Reversible fetch

Choose one exact platform folder and keep `--history` on both commands.
The preview estimates initial staging offline. Allow extra space for
downloads, cache and recovery data.

```shell
rom-meta fetch --data-root ./trial --platform gamegear --type metadata --source launchbox --history
rom-meta fetch --data-root ./trial --platform gamegear --type metadata --source launchbox --history --apply
```

Each changed source/type task records one [transaction](catalog-backups.md#local-history).
A failed or partial task discards its staged changes. Earlier tasks remain
committed. Check history after a publication warning. Undo excludes quota,
reports, caches and provider requests. Multi-platform fetch and external
download plans do not support recording.

## Add a reviewed mapping

Put verified provider names and IDs in `<data-root>/config/platforms.yaml`.

```yaml
"My Catalog Platform":
  aliases: [my-system]
  sources:
    launchbox: "Actual LaunchBox Platform"
    screenscraper: { id: 999, name: "Actual ScreenScraper System" }
```

Use verified provider IDs. A mapping change affects future matching.
Check the [platform registry](platform-selection.md) before adding aliases.

## External download plans

Choose one source and one artwork or video task.

```shell
rom-meta fetch --data-root ./trial --platform "Example Platform" --edition plus --source igdb --type artwork --plan ./art.jsonl
```

Omit `--edition` to include all playable editions. The default is JSONL.
Use a `.aria2` filename or `--plan-format aria2` for aria2. Without `--apply`,
the command writes the plan and skips downloads. EmuMovies still needs a
directory listing. Package plans use the existing EmuMovies cache paths.

Run the downloader from the catalog root. JSONL includes game and edition.
External downloaders write loose files. Use built-in fetch with `--apply`
for packed catalogs.

## IGDB relationships

Use `--source igdb --type metadata --refresh-relations` on one platform.
Preview before adding `--apply`. Existing relationship lists, including
empty lists, need `--force-overwrite` to refresh. An edition filter skips
shared game observations.

## Reviewed identity-only IGDB links

For known foreign IDs, follow [IGDB identity review](igdb-links.md).

## EmuMovies video directories

Match the exact normalized system or an explicit alias, then try HD, HQ
and SQ. A missing directory skips the task. Failed listings are errors.
An alias for PS3 Retail does not extend to PSN or hacks.

On PSP, a catalog-side No-Intro `(Minis)` collection label can match an untagged
media name. This applies to video and artwork, records `psp_minis_label` in match
evidence and keeps the original release key. Explicit source labels, regions,
other qualifiers and ambiguous owners remain significant; labels are not removed
globally. Provider coverage can still be incomplete.

## Progress, partial results and resume

**Operations** shows workers, bytes and task results. Use **Retry this stage**
or repeat the CLI command with `--apply` to resume. Normal retries reuse
successful work. Applied media reports under `.rommeta/runs/` list processed
candidates and failures. Items beyond a quota stop may be absent.

Hasheous shares a default request per second across workers and backs
off on HTTP 429. ScreenScraper stops at its daily quota. Incomplete
requests remain retryable.

## Primary spellings and saved negative results

LaunchBox tries primary names, then a unique region-labelled provider name for
the release's known region, then a compatible primary word-boundary variant such
as BattleCity/Battle City. Unscoped alternate names are descriptive. Collisions,
incompatible editions and known disjoint regions remain unmatched. Bounded hash
lookup and new defaults prefer official releases, retaining all-unofficial order.

OpenVGDB checks contradictory external identities conservatively: ignore transport
numbers, compare the same series/known region, and respect explicit same-card
regional/reissue associations. A coherent sibling release can expose a borrowed
predecessor reference. Opaque or unconfirmed differences do not prove a conflict;
arbitrary wrong prose/artwork still needs independent evidence.

Saved `not_found` results are skipped on normal resume. After a matcher/snapshot
fix, refresh just the affected provider.

```shell
rom-meta fetch --data-root "/path/to/catalog" --platform nes --source launchbox --type metadata --force-overwrite
rom-meta fetch --data-root "/path/to/catalog" --platform nes --source launchbox --type metadata --force-overwrite --apply
```

Review before apply. This replaces selected-provider results, including negatives;
other providers and explicit overrides remain. Headered/headerless hashes still
represent different bytes.

Keep digital datasets separate. `wiidigital`, `wiiueshop` and `ps3psn`
select digital catalogs. `wii`, `wiiu` and `ps3` address disc catalogs.
IGDB uses Wii and Wii U for both. EmuMovies separates their stores.
LaunchBox `Homebrew` and `Unlicensed` flags help classify unofficial titles
but cannot resolve an ambiguous edition.
