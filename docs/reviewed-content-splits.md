# Reviewed content splits

Use `catalog split` for separately distributed products on a shared card.
Keep regional versions, development builds and required installer discs
together. For two editions of one game, see [edition placement](catalog-v2.md#split-editions-inside-a-native-card).

```shell
rom-meta catalog split --data-root /catalog --review-plan split.json --history
rom-meta catalog split --data-root /catalog --review-plan split.json --history --apply
```

Stop writers before applying. Review [transaction costs](catalog-backups.md#local-history).
Use `--keep-backup` independently to retain the original.

A version 1 JSON plan names one platform and explicit groups. Each group has the
original folder, `game_sha256`, `fingerprints_sha256`, a review reason, two or more
parts, a complete extra-file mapping, and optional source routes. Every part has
a unique safe folder, title, opaque `content_key`, and nonempty exact release
names. Exactly one part retains the original folder. All releases must appear
exactly once; every fingerprint must still name one of them. Versioned/derived
and MAME bindings require a separate adapter and are rejected here.

Every file except the two root YAML documents needs its relative path, size,
`mtime_ns`, explicit target folder/path pairs and reason. `sha256` is optional.
Multiple destinations preserve deliberately shared artwork. Unplanned files,
stale inputs, unsafe paths, links, existing targets and collisions fail before
mutation. Media basenames/layouts are retained by the reviewed mapping; a label
in a filename alone does not prove ownership. An identity review uses exact release
directories and actual bytes matched to saved provider media hashes, retaining ambiguous original files on
the original card. Do not treat the opaque directory immediately after `_fold`
as a release directory.

Exact provider matches follow their releases. Multi-release matches
retain their payload with filtered references. Use `source_routes` for
unscoped records with a source, zero-based `match_index` and target.
Unknown root fields and unresolved records stay on the original card.

`fold.content_key` preserves reviewed boundaries. Different nonempty keys
block automatic regrouping. Matching keys alone cannot prove identity.
Keep the plan and recovery material private. See [publication checks](reviewed-fold-plans.md#platform-publication-checks).
