# Source setup

A prepared catalog works offline. Configure only providers you plan to fetch.

## Requirements

| Provider | Requirements |
| --- | --- |
| LaunchBox, OpenVGDB | No account. First use may download a full snapshot. |
| Hasheous | Public endpoint, usable ROM hashes or MAME component evidence |
| IGDB | Twitch Confidential app, 2FA, `client_id` and `client_secret`. [Setup](https://api-docs.igdb.com/#account-creation) |
| ScreenScraper | Account and authorized developer credentials. [API access](https://www.screenscraper.fr/webapi2.php) |
| EmuMovies | Account with [FTP Login](https://emumovies.com/faq/2-questions-about-the-ftp/) access |

EmuMovies uses FTPS. RAR/7z artwork packages need `7z`/`7zz`/`7za` (RAR also accepts
`unrar`/`rar`) in `PATH`, or an explicit
`sources.emumovies.tools.archive_extractor` path in `config/sources.yaml`.
ZIP packages and direct video files do not need this extractor.

## Configure

1. Run `rom-meta init "<catalog>"` if needed.
2. Copy `config/secrets.example.yaml` to `config/secrets.yaml` only if
   absent. Keep the file private and out of Git. Omit unused providers.

```yaml
schema_version: 0
sources:
  igdb:
    client_id: "your-twitch-client-id"
    client_secret: "your-twitch-client-secret"
  screenscraper:
    username: "your-screenscraper-login"
    password: "your-screenscraper-password"
    dev_id: "your-authorized-developer-id"
    dev_password: "your-authorized-developer-password"
  emumovies:
    username: "your-ftp-login"
    password: "your-ftp-password"
```

3. Enable sources in `config/sources.yaml`. Credentials alone do not enable
   downloads. Keep secrets in the separate file.

```yaml
fetch:
  metadata:
    - launchbox
    - openvgdb
    - hasheous
    - igdb
    - screenscraper
  artwork:
    - launchbox
    - openvgdb
    - igdb
    - screenscraper
    - emumovies
  video:
    - emumovies
```

## Check

```shell
rom-meta sources list --data-root "<catalog>"
rom-meta fetch --data-root "<catalog>" --platform nes --source igdb --type metadata --limit 1
```

`sources list` checks missing fields locally. A preview may contact
providers and cache data. `--limit` restricts cards, not snapshot downloads.
See [fetch selection](fetch.md).

## Environment variables

To use environment values, replace only `sources.igdb.credentials` in
`config/sources.yaml`, for example:

```yaml
credentials:
  type: env
  client_id: ROMMETA_IGDB_CLIENT_ID
  client_secret: ROMMETA_IGDB_CLIENT_SECRET
```

Set the referenced variables for the RomMeta process. The default
secrets mapping does not use arbitrary environment variables.
`ROMMETA_API_TOKEN` protects [your server](catalog-api.md#optional-access-protection).
