# Import existing gamelists

Harvest private ES-DE/EmulationStation metadata and explicitly referenced local
images, MP4 videos and PDF manuals into an existing v1 or v2 catalog:

```shell
rom-meta gamelist import /path/to/gamelist.xml --data-root /path/to/catalog --collection personal --language ru --report /path/to/preview.json
rom-meta gamelist import /path/to/gamelist.xml --data-root /path/to/catalog --collection personal --language ru --report /path/to/import.json --apply
```

Use `--platform` if `provider.system` cannot resolve the catalog folder.
For a ZIP with several lists specify `--member system/gamelist.xml`.
Only the XML and referenced media are read.

`--collection` accepts lowercase letters, digits, hyphens and underscores.
It creates `gamelist.<collection>`. Set description language independently
of ROM language. Use `--origin` to keep a stable relative source ID after
moving a list. Repeating an unchanged import writes nothing.

## Matching

1. Complete basenames, keys, authority names and release aliases take
   precedence. The legacy fallback recognizes `(U)`, `(E)`, `(UE)` and
   `[!]` while retaining edition, region and revision constraints.
2. Optional `--match-md5` checks reported hashes first for single-file
   releases. No match falls back to names. Conflicts, modifications and
   paths marked with `--md5-review-path` stay in review.
3. For older NES headers, combine `--match-md5` with `--nes-rom-root`.
   RomMeta reads local NES files or single-ROM ZIPs and compares headers
   in memory after checking registered size and MD5. It skips unsupported
   console fields and extended sizes.

These associations add no fingerprints, verified dump claims or fold
evidence. Inspect ambiguous entries in the private report.

## Media

| XML tag | Default catalog role |
| --- | --- |
| `image` | Screenshot; a `boxart`/`covers` directory selects box front |
| `thumbnail` | Box front |
| `marquee` | Logo |
| `video` | Gameplay video (MP4) |
| `fanart` | Fanart image |
| `manual` | Manual (PDF) |

Override a role with `--media-role thumbnail=screenshot` or exclude it
with `--media-role image=ignore`. Missing files leave previous references
intact. Available data may be imported with an incomplete exit status.

Keep media under the XML directory. Absolute paths, traversal, symlink
escapes, remote URLs and inferred locations are unsupported. YAML retains
source paths and SHA-256. Distinct files get numbered names.

The default source policy is `redistribution: private`. Keep input packs, media,
reports and `.rommeta/imports/` outside Git. Applied imports retain original YAML
and a receipt there; failed publication retains its prepared stage. Recover
selected original YAML through ordinary catalog tools if needed. Catalog writers
must run sequentially.

Use the full source ID in an export profile.

```yaml
schema_version: 1
target: es-de
selection:
  description:
    languages: [ru, en]
    sources: [gamelist.personal, screenscraper, launchbox]
  media:
    cover:
      sources: [gamelist.personal, launchbox, screenscraper]
    video:
      sources: [gamelist.personal, emumovies, screenscraper]
```

## Import into a v2 catalog

Repeated keys need a unique alias, authority name, legacy key or eligible
MD5. The default edition cannot settle ambiguity. A changed owner produces
`binding-needs-review` and preserves the earlier observation.

Artwork needs a unique release folder. Without one, RomMeta imports
metadata and reports the media gap. Changed content gets a fresh name.

## Rename previously imported media

For v1 cards, preview and apply the same naming rules without the original packs:

```shell
rom-meta gamelist media-names --data-root /path/to/catalog --collection personal --report /path/to/names-preview.json
rom-meta gamelist media-names --data-root /path/to/catalog --collection personal --report /path/to/names-applied.json --apply
```

Limit to one folder with `--platform`. The command checks loose and packed
files and updates YAML links. Retain the receipt under `.rommeta/imports/`
to update external profile pins. Repeat to verify no further changes.
