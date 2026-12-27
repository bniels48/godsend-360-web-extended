# Backend HTTP API

The backend listens on port `8080` by default (configurable via Electron `Backend server port` or `GODSEND_PORT`). Endpoints used by the Lua script:

| Method | Path | Description |
|--------|------|-------------|
| GET | `/browse?platform=<p>` | Game list (pipe-separated); `platform` includes `xbox360`, `xbox`, `xbla`, `digital`, `dlc`, `xblig`, `games`, `local`, `rom_<sysid>`, plus the dlxbgame.com libraries `dlxb` (ISOs) and `dlxb_rgh` (Jtag/RGH). Optional `source=minerva\|ia` limits the list to one catalog when both are merged by default. The dlxbgame platforms are served from the bundled scrape and ignore `source`; titles whose links are all marked dead are omitted. |
| GET | `/status?game=<name>` | Poll job state: `Idle`, `Processing`, `Ready`, `Error`, `Missing` |
| GET | `/queue` | List all active and completed jobs |
| GET | `/trigger?game=<name>&platform=<p>` | Start processing a game (Aurora uses GET) |
| GET | `/register?game=<name>&ip=<xbox-ip>&drive=...&platform=...` | Register the console IP and drive for FTP transfer |
| GET | `/files/<name>/...` | Serve finished GOD/archive files to the Xbox over HTTP |
| GET/POST | `/queue/remove?game=<name>` | Cancel and remove one job (`game` omitted clears all); Aurora uses GET |
| GET/POST | `/queue/pause?game=<name>` | Pause a running download; 409 if the job is not downloading. `/queue` marks jobs that can pause with `pausable` |
| GET/POST | `/queue/resume?game=<name>` | Carry on with a paused download |
| GET | `/cache-status` | Per-platform cache build state and counts (includes `dlxb` for the dlxbgame.com scrape, with `alive`/`dead` link counts) |
| GET | `/cache-refresh?platform=<p>` | Trigger cache rebuild (`all`, an IA platform, `dlxb` / `dlxb_rgh` for a whole-site dlxbgame.com re-scrape, or `rom_<sysid>`); Electron uses GET |
| GET | `/disc-info` | Disc type and recommended install format, from a local ISO in the Transfer folder or else from the name (used by the multi-disc install picker) |
| GET | `/data/status` | Returns `active_jobs`, `pending_ftp_jobs`, `local_data_mb` - used by Electron clear-data UI |
| GET | `/data/clear` | Cancels all jobs and pending FTP transfers, wipes `Ready/` and `Temp/` |
| GET | `/config` | Returns server-side config readable by Lua (currently `default_drive`) |
| GET | `/debug` | HTML snapshot of cache, transfer folder, ready games, and active jobs for browser-side diagnostics |
| GET | `/content/discover?titleId=<id>` | Combined DLC discovery: scans installed DLC on the Xbox plus Minerva / Internet Archive candidates for the title |
| GET | `/content/tu?title_id=<id>[&game_name=<name>]` | List Title Updates for the title from XboxUnity, Minerva and the Internet Archive No-Intro TU set (matched by name; `game_name` helps) |
| GET | `/content/installed?titleId=<id>` | List only the DLC / TU already installed on the Xbox for the title |
| GET | `/content/sources?titleId=<id>` | Available download sources (Minerva, Internet Archive, XboxUnity) for a content item |
| POST | `/content/queue` | Queue a DLC / TU download + FTP install; supports Minerva torrent and direct-URL paths |
| POST | `/content/set-active` | Activate / deactivate an installed Title Update via FTP rename (auto-disables sibling TUs in the same folder) |
| GET | `/saves/discover?titleId=<id>` | List Xbox profiles (XUID, gamertag) with saves for a title; `titleId` optional |
| GET | `/saves/list?titleId=<id>&profileId=<xuid>` | List individual save files for a profile + title |
| POST | `/saves/download` | Download save files (or entire profile package) to the local backup folder |
| POST | `/saves/delete` | Delete a save folder on the Xbox |
| POST | `/saves/copy` | Copy saves between profiles or drives |
| POST | `/saves/backup-all` | Bulk-pull every profile package and per-game save for every profile on the connected Xbox into the local backup folder |
| GET | `/saves/keyvault-status` | Report whether a usable KeyVault is present (needed to re-sign profile saves for cross-profile copy) |
| GET | `/launchini/list` | List launch.ini profiles in `Hdd:\launch_ini`, the applied profile and the ReLive theme |
| GET | `/launchini/file` | Read a profile, or the live launch.ini when `name` is empty |
| POST | `/launchini/save` | Save a profile (or the live launch.ini when `name` is empty); `overwrite` required to replace |
| POST | `/launchini/apply` | Replace launch.ini with a profile, keep `launch.ini.bak`, optionally set the ReLive theme |
| POST | `/launchini/delete` | Delete a profile |
| POST | `/webui/xbox/game/delete` | Delete an installed game plus its DLC and title updates (saves kept) |
| GET | `/webui/xbox/game/deleted` | Deleted games Aurora has not dropped yet |
| GET | `/webui/salvia/sources` | Minerva sets per Salvia roms folder, with cache state |
| POST | `/webui/salvia/root` | Remember Salvia's roms folder for an Xbox (`ip`, `path`) |
| GET | `/webui/salvia/index` | Salvia's games, saves, states and cheats from the server's index (`ip`, `rev`, `refresh=1`, `folder`); never waits on the Xbox |
| GET | `/webui/salvia/ia` | Games in a system's Internet Archive links (`folder`, `refresh=1`), with state and per-link errors |
| GET/POST | `/webui/salvia/ia/links` | Internet Archive links per Salvia system; POST `folder` and comma-separated `links` (empty removes them) |
| POST | `/tools/probe-iso` | Probe ISO disc metadata (title ID, media ID, disc number) without converting |
| POST | `/tools/iso2god` | Convert a local ISO file to Games on Demand format |
| POST | `/tools/iso2xex` | Convert a local ISO file to XEX folder format |
| POST | `/rxea/decode` | Decode an Aurora RXEA `.asset` file to PNG images (returns JSON with slot→PNG data) |
| POST | `/rxea/encode?slot=N` | Encode a PNG/JPEG/image into an RXEA `.asset` file (returns raw RXEA bytes) |
| POST | `/rxea/encode-multi` | Encode multiple slot images into a single RXEA `.asset` file in one call |
| GET | `/ftp/ping` | Test FTP connectivity to the Xbox |
| GET | `/ftp/test` | Verbose FTP connection test with detailed diagnostics |
| POST | `/ftp/list` | List directory contents on the Xbox via FTP |
| POST | `/ftp/mkdir` | Create a directory on the Xbox via FTP |
| POST | `/ftp/delete` | Delete a file or directory on the Xbox via FTP |
| POST | `/ftp/rename` | Rename/move a file or directory on the Xbox via FTP |
| POST | `/ftp/size` | Get file size on the Xbox via FTP |
| POST | `/ftp/download-file` | Download a file from the Xbox via FTP |
| POST | `/ftp/upload-file` | Upload a single file to the Xbox via FTP |
| GET | `/ftp/drives` | List Xbox drives (filters to valid `Hdd\d*`/`Usb\d+` patterns) |
| POST | `/ftp/batch` | Execute multiple FTP operations over a single connection (list, size, download, upload, ensure_dir, remove, cd, pwd). Optional `lock_wait_ms` bounds how long the call waits for the per-IP FTP lock; if not acquired, responds `{ok:false, busy:true}` so callers can fall back to cached data |
| POST | `/ftp/upload` | Queue a tracked async FTP upload job with progress reporting |
| POST | `/ftp/copy` | Queue a tracked async FTP copy job (download + re-upload) |
| POST | `/ftp/move-game` | Queue a tracked async game drive move (rename or download-reupload-delete) |
| POST | `/ftp/upload-scripts` | Queue a tracked async Aurora scripts upload |
| GET | `/ftp/jobs` | List all active and completed FTP Manager jobs |
| POST | `/ftp/jobs/remove` | Remove an FTP Manager job from the list |
| POST | `/mcp` | MCP (Streamable HTTP, JSON responses). Registered by default; `GODSEND_MCP_ENABLED=0` turns it off. Only answers loopback clients with no foreign `Origin` and no `X-Forwarded-For`/`Forwarded` header. One tool per route above, except `/files/`, `/debug` and `/rxea/*` (binary or HTML responses) |

## Runtime folders

The backend creates these under its working directory (or `GODSEND_HOME` if set):

| Folder | Purpose |
|--------|---------|
| `Transfer/` | Drop ISOs here for local-library installs (used instead of downloading from IA) |
| `Ready/` | Staging area for GOD/archive files pending FTP transfer; also used by `pending_ftp/` job tracking |
| `Temp/` | Working directory for in-progress conversions (extract, ISO→GOD, FTP staging, save keyvault pulls) |
| `Temp/torrent-dl/` | Default aria2c Minerva torrent download staging (`gd-dl-*` folders); override with `GODSEND_TORRENT_TEMP` |
| `cache/` | Cached Internet Archive game metadata (avoids re-fetching on each launch) |
| `Saves/` | Local backup of Xbox profiles and save files; layout `<gamertag> (<XUID>)/<gameName> - <titleID>/<files>`, profile STFS at `<gamertag> (<XUID>)/Profile/<XUID>` |

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `GODSEND_HOME` | binary directory | Root path for Transfer/Ready/Temp/cache |
| `GODSEND_TORRENT_TEMP` | `$GODSEND_HOME/Temp/torrent-dl` | aria2c Minerva torrent download staging (`.torrent` scratch + `gd-dl-*` folders) |
| `GODSEND_WORK_DIR` | (unset: `$GODSEND_HOME/Temp`) | Folder to unpack and convert games in, one at a time. Put it on a fast local disk; used while it has 18 GB free |
| `GODSEND_TRANSFER` | `$GODSEND_HOME/Transfer` | Override Transfer folder path independently |
| `GODSEND_IA_COOKIE` | - | `logged-in-user=…; logged-in-sig=…` session cookie for IA auth |
| `GODSEND_IA_AUTHORIZATION` | - | Bearer token as an alternative to cookie auth |
| `GODSEND_IA_MAX_CONNECTIONS` | `16` | Max concurrent HTTP range requests per large IA / EdgeEmu download (1-32). Optional. |
| `GODSEND_IA_CONCURRENCY` | - | Legacy alias for `GODSEND_IA_MAX_CONNECTIONS` (same clamp 1-32). |
| `GODSEND_DEBRID_PROVIDER` | `none` | Active debrid provider: `none`, `realdebrid`, or `torbox`. When not `none`, torrent (both providers) and Internet Archive (TorBox only) downloads first cache on the provider for up to 60s and pull the direct HTTP link, falling back to the native source on timeout or error. |
| `GODSEND_REALDEBRID_KEY` | - | Real-Debrid API key (private token). Required when provider is `realdebrid`. |
| `GODSEND_TORBOX_KEY` | - | TorBox API key. Required when provider is `torbox`. |
| `GODSEND_PORT` | `8080` | Backend listen port |
| `GODSEND_FTP_USER` | - | FTP username for the Xbox (default `xboxftp`) |
| `GODSEND_XBOX_TRANSPORT` | - | How the backend reaches consoles: `auto` (default; xbdm for installs, either protocol for reads), `ftp` (Aurora FTP only) or `xbdm` (debug monitor only). Overrides the web UI setting |
| `GODSEND_FTP_PASS` | - | FTP password for the Xbox (default `xboxftp`) |
| `GODSEND_ROM_PATH` | `Emulators\RetroArch\roms` | Drive-relative ROM install path |
| `GODSEND_DEFAULT_DRIVE` | - | Default Xbox destination drive (e.g. `Hdd1:`); when set, Aurora skips the drive picker |
| `GODSEND_ARIA2_LISTEN_PORT` | - | Override BitTorrent listen port used by aria2c (Minerva downloads) |
| `GODSEND_ARIA2_DHT_PORT` | - | Override DHT listen port used by aria2c |
| `GODSEND_SAVE_BACKUP` | `$GODSEND_HOME/Transfer` | Override the local save-backup folder (defaults to the Transfer folder) |
| `GODSEND_CUSTOM_GOD_PATH` | (none) | Override the Xbox FTP subfolder for GOD-format installs (default `GOD`) |
| `GODSEND_CUSTOM_XEX_PATH` | (none) | Override the Xbox FTP subfolder for XEX-format installs (default `XEX`) |
| `GODSEND_MCP_ENABLED` | (unset, on) | MCP endpoint at `/mcp` is on by default; `0`/`false`/`off`/`no` turns it off. Loopback only; requests through a reverse proxy or tunnel are refused. The desktop app passes the **MCP server** setting as `1`/`0` and an explicit `0` in its environment wins |
| `GODSEND_CF_SOLVER_URL` | (unset) | FlareSolverr-compatible solver base URL (e.g. `http://192.168.1.184:8191`, Byparr works). Used to clear Cloudflare on dlxbgame.com ad-gate and container pages. The desktop app starts a bundled solver when one is present and passes this automatically. |
| `GODSEND_SCRAPE_PROXIES` | (unset) | Comma list of `socks5://[user:pass@]host:port` or `http://host:port` proxies for the dlxbgame scrape and host resolution. Plain `host:port` means SOCKS5. Requests rotate round-robin. |
| `GODSEND_TOR_CONTROL` | (unset) | Tor control port (e.g. `127.0.0.1:9051`). When set, the scraper sends `SIGNAL NEWNYM` to rotate the Tor exit before batches and after a rate limit. |
| `GODSEND_TOR_PASSWORD` | (unset) | Password for the Tor control port, if `HashedControlPassword` is configured. |
| `GODSEND_SKIP_ARIA2_BOOTSTRAP` | (unset) | Skip the macOS aria2c Homebrew bootstrap at startup |
| `GODSEND_NO_GUI_ELEVATION` | (unset) | Disable GUI sudo prompting during the macOS aria2c bootstrap |
