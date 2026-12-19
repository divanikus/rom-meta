# Reviewed IGDB identity links

Use this when Hasheous points to an IGDB entry. Verify the product,
aliases and platform before accepting a link. This fetches identity only.

## Review a bounded selection

Keep reviews private. Use 1–500 entries on one exact platform. Hash the
current `game.yaml` with SHA-256. For v2 use `schema_version: 2` and a
unique game/edition pair per row. All editions of one game share the
document hash. An optional `--edition` must agree with every row.

The following example targets v1.

```json
{
  "schema_version": 1,
  "platform": "Example Platform",
  "platform_id": 123,
  "entries": [
    {
      "game": "platforms/Example Platform/Example Card",
      "expected_sha256": "replace-with-64-hex-current-game-yaml-sha256",
      "from_id": 456,
      "action": "confirm",
      "reason": "Official exact platform/product verified",
      "evidence": ["https://www.igdb.com/games/verified-source-slug"]
    }
  ]
}
```

Choose `confirm`, `replace` with a verified `to_id`, or `suppress`.
`from_id` must agree with every visible Hasheous reference in scope.
Use public HTTPS evidence. Keep credentials out of arguments and reviews.

## Refresh only these known identities

[Configure IGDB](source-setup.md) and back up the selected YAML files.

```shell
rom-meta fetch --data-root /path/to/metadata --platform 'Example Platform' --source igdb --type metadata --refresh-links --link-review /path/to/links.json
rom-meta fetch --data-root /path/to/metadata --platform 'Example Platform' --source igdb --type metadata --refresh-links --link-review /path/to/links.json --apply
```

Preview may query IGDB and write the private cache. Apply rechecks hashes
and platform, ID and page details. V2 changes belong to the edition and
publish together. A legacy partial write needs a fresh review for remaining
files. Raw Hasheous data survives.

Identical completed decisions produce no changes. New decisions require
current hashes. Restart a fixed API selection before replanning.

## Correct an already inherited native ID

Source curation alone does not authorize overwriting an existing RomM identity.
The [server importer](romm-server-importer.md) has a separate opt-in:

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer plan --api http://rommeta-api:8788 --platform-id 49 --romm-rom-root 'roms/Sega - Game Gear' --repair-igdb-references --out /work/igdb-plan.json
```

Review each `REVIEWED IGDB` row. Corrections require the exact old ID,
empty native slug and IGDB metadata, clear locks and verified replacement
evidence or a suppressed slot. Grouping may change.

Preflight with `apply --plan`. Add `--apply --out <new-receipt>` only
after review. A fresh plan using the same repair flag should propose
no changes. Never replay the old plan.
