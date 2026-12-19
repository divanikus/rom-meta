# Reviewed fold plans

Use `--review-plan` to confirm exact groups when [regional identity](regional-content-identity.md)
cannot be established automatically. Keep uncertain groups out.

```powershell
rom-meta catalog fold --data-root ./trial --review-plan ./plan.json --details
rom-meta catalog fold --data-root ./trial --review-plan ./plan.json --apply
```

Review the preview before applying. Use exact folders and current hashes.
Each card may occur once. Each group needs a reason and at least two
members. Optional `primary_candidates` restricts which folders can supply
the title and default release.

```json
{
  "version": 1,
  "groups": [
    {
      "platform": "Example Console",
      "reason": "Independent evidence confirms these regional releases have the same content.",
      "members": [
        {
          "folder": "Example Game",
          "game_sha256": "<64 hexadecimal digits from game.yaml>",
          "fingerprints_sha256": "<64 hexadecimal digits from fingerprints.yaml>"
        },
        {
          "folder": "Regional Game Title",
          "game_sha256": "<64 hexadecimal digits from game.yaml>",
          "fingerprints_sha256": "<64 hexadecimal digits from fingerprints.yaml>"
        }
      ],
      "primary_candidates": ["Example Game"]
    }
  ]
}
```

For a [v2 split](reviewed-content-splits.md), specify whole `editions` or
qualified `targets` such as `[{"edition":"plus","release":"usa"}]`.
Bare keys must be unambiguous.

## Confirmed development-release parents

Set `development_parent` to the sole primary's folder. Other members must
contain only development releases compatible with an existing product in
that parent. Independent supplements and commercial cards are rejected.

## Explicit content-equivalence review

Alternatively, supply all four fields in `identity_review`.

- `content_key`: `reviewed.` followed by a SHA256 hex value for the reviewed identity.
- `previous_keys`: every member folder mapped to its exact current key, including empty keys.
- `releases`: every exact member release name, once, without omissions or additions.
- `references`: nonempty absolute HTTPS URLs identifying the independent proof.

Keep the current hashes and reason. This option excludes `development_parent`.
It can replace obsolete keys for confirmed regional or expanded editions.
Retain separate provider IDs and media. It creates no global matching rule.

## Platform publication checks

Stop external writers. Preflight checks selected members before the first
write and again in staging. Conflicting fields or duplicate release
payloads block publication. Sidecar checks can miss external changes that
preserve size, permissions and timestamps.

Use `--history` on preview and apply for [undo](catalog-backups.md#local-history).
`--keep-backup` retains originals separately. A published plan is single-use.
After partial success check committed platforms and regenerate the plan
for remaining members. Never substitute fresh hashes without review.
