# Import offline metadata into RomM

**Highly experimental.** Use the [server importer](../examples/romm-importer/README.md)
matching RomM 5.4.1, 5.5.1 or 5.5.2 exactly. It needs native database,
Redis, library and Resources access. A website login is insufficient.
Use fresh plans after an upgrade.

## 1. Scan games in RomM

Scan games first. In the importer environment list native names.

```shell
python importer.py platforms
```

Match physical folders to catalog folders or explicit metadata aliases.
CLI selector aliases alone cannot establish this link.

## 2. Start rom-meta once for the whole metadata catalog

Use the [RomM profile](../examples/export-romm-api.yaml) and a trusted
network. For a protected API set the same `ROMMETA_API_TOKEN` (at least
32 characters) in both private environments. Use TLS outside that network.

```shell
rom-meta serve --data-root "<metadata catalog>" --profile "<export-romm-api.yaml>" --addr 0.0.0.0:8787
```

## 3. Prepare an import

Replace `<rom-meta-host>` throughout. Keep the plan, parts and receipts
together outside Git. Use fresh output names.

```shell
python importer.py plan --all --api http://<rom-meta-host>:8787 --out plan.json
```

Replace `--all` with one or more `--platform "Sega Game Gear"` options
to limit the scope. Repeated `--match` filters use case-insensitive OR.
`--limit 20` samples each platform after filtering.

Check skipped inputs, grouping risks, fields and media space. CHD headers
and complete names can select metadata without verifying bytes.
[See identity limits](catalog-api.md#catalog-names-for-other-formats).

Regional titles can fill empty or scanner-generated names. Custom names
and locks survive. Translations use the regional original title and keep
their own credits in `providers.derivative`. Ambiguous provider IDs stay
out of the update.

## 4. Check and import

Stop scans, edits and catalog writes. The first command runs preflight.
Run the second only after reviewing the plan.

```shell
python importer.py apply --plan plan.json
python importer.py apply --plan plan.json --apply --out result.json
```

Apply verifies inputs and media and commits in parts. Earlier parts
survive failure. Keep the receipt and prepare a fresh plan for remaining
work. Never replay a stale plan.

For a read-only check, repeat the same platform and filter selection.

```shell
python importer.py check --all --api http://<rom-meta-host>:8787 --out check.json
```

Expect zero changes and media bytes on unchanged input. `check` verifies
metadata, stored references and ROM observations. It skips Resources
content and cannot authorize writes.

## 5. Add games or metadata later

Scan new games, then repeat planning and import. Restart the API after
external catalog edits.

## Correct grouping and refresh cover choices without reimporting other media

Capture the baseline **before** changing the profile.

```shell
python importer.py cover-baseline --platform "Sega Game Gear" --api http://<rom-meta-host>:8787 --out covers-before.json
```

Update the policy, restart only RomMeta, then preview. Use the same
platforms and filters in both steps.

```shell
python importer.py refresh --platform "Sega Game Gear" --api http://<rom-meta-host>:8787 --cover-baseline covers-before.json --out update.json
```

Review conflicts and the quality report. Replacement requires a changed
source and an unlocked cover pair matching the baseline. Old files remain.
Apply only after checking all proposed fields.

```shell
python importer.py apply --plan update.json --apply --out update-result.json
```

Repeat `refresh` with the original baseline and a new filename.
`--reuse-plan` can speed up draft planning. Changed targets are reread
before writing. Keep the parent and parts together.

To correct an earlier shared title, add `imported_name` to a **copy**
of the matching baseline row only with proof of the prior import. The
original name, lock state, cover and input hash must still qualify.
Edition and selected titles must agree. Variants and name-only matches
are ineligible. See [cover review](cover-refresh.md) and [IGDB repair](igdb-links.md).
