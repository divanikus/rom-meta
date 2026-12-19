# Prefer a flat front and refresh reviewed native covers

For routine updates use [batch refresh](romm-import-guide.md#correct-grouping-and-refresh-cover-choices-without-reimporting-other-media).
For individual covers use the review below.

The [RomM profile](../examples/export-romm-api.yaml) ranks region before
style. `region-preference` breaks ties within a matched region list.
LaunchBox and ScreenScraper can supply style evidence. Unknown images
stay unknown. Inspect the actual cover.

```yaml
selection:
  media:
    cover:
      order: [region, region-preference, style, variant, source, scope, format]
      styles: [flat-front, unknown, front-spine]
      variants: [original, unknown, reconstructed, fanart]
```

## Human baseline, selection preview, apply and repeat

Capture a baseline **before changing the profile or restarting the API**.

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer plan --api http://rommeta-api:8787 --platform 'Sega Game Gear' --out /work/covers-before-plan.json --export-cover-review /work/cover-review.json
```

Check paths, sizes and hashes against owner choices and prior receipts.
Remove unreviewed entries. Back up the profile, select the new policy and
restart only the read-only API. Wait for health.

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer plan --api http://rommeta-api:8787 --platform 'Sega Game Gear' --refresh-covers /work/cover-review.json --out /work/covers-plan.json
```

Review every `REVIEWED COVER` line. For cover-only work allow only
`path_cover_l`, `path_cover_s` and their derivatives. The plan can also
fill blank metadata. Hold unexpected changes. Exact paths, hashes and
sizes must match. Refresh may bypass `url_cover` but respects path locks.

```shell
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer apply --plan /work/covers-plan.json
docker compose --env-file deployment.env -f compose.yaml --profile tools run --rm importer apply --plan /work/covers-plan.json --apply --out /work/covers-receipt.json
```

Run preflight before applying. Keep the receipt, original bytes and
review for recovery. Repeat the same review with a fresh output path.
Expect zero changes. Never replay a stale plan.
