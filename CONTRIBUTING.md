# Contributing

See [AGENTS.md](AGENTS.md) for repository rules. Use the Go version in
[go.mod](go.mod). Format Go with `gofmt`, add focused tests and update
the affected guide.

## Checks

```shell
go test ./...
go vet ./...
python -m unittest discover -s scripts -p 'test_*.py'
python -m unittest discover -s examples/romm-importer -p 'test_*.py'
```

Run from a clean checkout. Go scans ignored scratch directories too.
Python tests need Python 3.10+, Pillow and PyYAML with LibYAML. The RomM
fixtures run without a live database.

Use synthetic or redistributable fixtures. Keep credentials, private paths,
real catalogs, ROMs, BIOS, downloaded media, plans and receipts out of Git.

## Packaging

Build from a clean commit. The first command builds both programs for
Windows amd64 and Linux amd64/arm64. The second selects one package.

```powershell
./scripts/build-release.ps1 -Version 0.5.0
```

```powershell
./scripts/build-release.ps1 -Version 0.5.0 -Program prepare-variants -Platform windows-amd64
```

Check extracted binaries, versions and `SHA256SUMS` under `bin/releases/`.
The script includes dependency licenses and guides from
[the public manifest](packaging/public-files.json). It creates no tags,
uploads or deployments. `scripts/prepare-public-repository.py` copies
selected tracked files into a new directory without Git history.

## Web UI source layout

In `internal/serveui`, `operations.go` manages jobs and `assets.go` embeds
the browser bundles. Workflow handlers own execution. Tests load
`/catalog-edit.js` and `/export.js` in production order. No separate
frontend build is required.
