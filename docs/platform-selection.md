# Select platforms and explain ROM folders

List platforms and explain folder choices without hashing ROMs.

```powershell
rom-meta platforms list --data-root "D:\Catalog"
rom-meta platforms list --data-root "D:\Catalog" --rom-root "D:\ROMs"
rom-meta platforms list --api "http://catalog-host:8787" --rom-root "D:\ROMs"
rom-meta platforms list --data-root "D:\Catalog" --full --format json
rom-meta export --list-platforms --data-root "D:\Catalog" --rom-root "D:\ROMs"
```

Without a catalog the list uses the built-in registry. `--full` includes
systems missing from your catalog. Use `--format json` for capabilities
or `--format yaml` for editable mappings. `export --list-systems` is a
compatibility alias.

## Codes, names and aliases

These select the same Game Boy platform:

```powershell
rom-meta export --target launchbox --data-root "D:\Catalog" --platform gb --rom-root "D:\ROMs\Nintendo - Game Boy" --destination "D:\LaunchBox"
rom-meta export --target launchbox --data-root "D:\Catalog" --platform "Nintendo - Game Boy" --rom-root "D:\ROMs\Nintendo - Game Boy" --destination "D:\LaunchBox"
```

Multiple selection accepts the same values, separated by commas:

```powershell
rom-meta export --target launchbox --data-root "D:\Catalog" --platforms "gb,Nintendo - Game Boy Advance" --rom-root "D:\ROMs" --destination "D:\LaunchBox"
rom-meta export --target launchbox --data-root "D:\Catalog" --all --rom-root "D:\ROMs" --destination "D:\LaunchBox"
```

`--platform` takes one system's ROM directory. `--platforms` and `--all`
scan immediate visible system folders and recurse within each selected
folder. Review the plan before adding `--apply`.

## How a directory gets its platform

1. Match a unique canonical name, then explicit aliases, then provider
   names. Ignore case and separators but retain all letters and digits.
2. Select the reader from the explicit code, folder or platform default.
   Extensions and archive members never decide the system.
3. Resolve the catalog through `_platform.yaml`. Competing headers remain
   ambiguous. Only then inspect files and establish identity.

A known ancestor can identify a nested translation folder. Set `--platform`
for an unknown folder such as `Incoming`. A conflicting known name fails.
`--all` reports skipped or duplicate folders. Explicit ambiguous selections
fail. Use one exact ROM root to disambiguate.

## Local names

Add aliases in the catalog's `config/platforms.yaml`:

```yaml
Nintendo - Game Boy:
  aliases: [My Pocket Collection]
```

Legacy `platform_aliases` in `config/sources.yaml` still work. Only
unambiguous aliases qualify. Update the server to expose API-only aliases.
