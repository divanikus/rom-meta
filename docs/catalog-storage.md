# Catalog storage

Loose YAML and media are the default. A packed platform declares its
layout in `catalog-storage.yaml`. Keep the marker and all required packs
together.

```text
platforms/<platform>/
  catalog-storage.yaml     # version: 1; layout: game-source-zip; archive: torrentzip
  _platform.yaml
  _catalog.yaml
  <game>/
    metadata.zip           # game.yaml, fingerprints.yaml, other metadata sidecars
    artwork.launchbox.zip
    artwork.screenscraper.zip
    video.emumovies.zip
    media.<source>.zip     # other registered media
```

Paths stay relative to the game. An edit rewrites the affected pack in
TorrentZip form and changes its hashes. Store and Deflate are supported.
Encrypted members, symlinks, unsafe paths and duplicate or case-colliding
names fail. Never keep both loose and packed copies.

`catalog-conversion.pending` blocks incomplete conversion. Discovery skips
`.old`, `.old.*` and `.converting` roots. Stop writers before external edits,
verify the result and restart the server.

Removing a media pack leaves provider evidence and redistribution rules
intact. See [source policy](portable-metadata.md#media-provenance-and-rights).
