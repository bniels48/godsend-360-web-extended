# Building

You need Go 1.24 or newer and Node 20 or newer. ISO conversion and archive
extraction are done in Go, so no other tools are needed to build. At run time,
BitTorrent downloads from Minerva need `aria2c` on the machine.

## The server

The web console is built first and embedded into the Go binary, so build it
before the server.

```bash
npm --prefix web ci
npm --prefix web run build      # writes to src/server/interfaces/http/webui
CGO_ENABLED=0 go build -C src/server -o ../../godsend .
```

Set `GOOS` and `GOARCH` to cross-compile, for example `GOOS=linux GOARCH=arm64`.
The `npm run build:server:*` scripts in the root `package.json` cross-compile
into `dist/`, but they do not build the web console, so run the two `npm`
commands above first.

On Linux, `scripts/godsend-deploy.sh` does all of this, runs the tests,
installs a systemd service and rolls back on failure. See
[headless-setup.md](headless-setup.md).

## The Launch Mode plugin

`src/launchmode/` is a DashLaunch plugin in C. It builds on Linux without
Microsoft's SDK: clang and lld 18 or newer make an ELF, and `xex-link` from
[Xenon Forge](https://github.com/landaire/xenon-forge) packs it.

```bash
src/launchmode/test.sh                                      # x86-64 Linux
XEX_LINK=/path/to/xex-link src/launchmode/build.sh          # build/LaunchMode.xex
```

Copy `LaunchMode.xex` to `Hdd:\`, set a free slot in launch.ini, for example
`plugin5 = Hdd:\LaunchMode.xex`, and restart. It is made for dashboard 17559.
It writes `Hdd:\LaunchMode.log` at start and on each use. If it misbehaves,
clear that slot in launch.ini or delete the file. If a start froze or was
cut off in its first 15 seconds or so, the plugin stays idle for one boot.

## Tests and checks

```bash
cd src/server
go vet ./...
go test ./...
go test -race ./infrastructure/... ./services/...
```

The web console type-checks as part of `npm --prefix web run build`.

## Web console development

`npm --prefix web run dev` starts Vite with hot reload. It proxies API calls to
the server named by `GODSEND_DEV_BACKEND`, so point that at a running server.
See [../web/README.md](../web/README.md).

## Desktop app (optional)

The Electron app in `src/electron-app/` wraps the server in a desktop window.
It is not required and has no published builds. From the repository root,
`npm install` then `npm run build` builds the Go binaries and the installer for
your OS.

## Repository layout

```
web/                    React web console (Vite), embedded into the server
src/server/             Go backend
  app/                    Settings, sources, environment and transport config
  models/                 Domain types
  services/               cache, content (DLC/TU), local, pipeline, saves
  infrastructure/         xboxfs (xbdm and FTP behind one interface), xbdm,
                          transfer, download, torrent, debrid, dlxb, proxy
  interfaces/http/        Router, handlers, embedded web console
  utils/                  ISO to GOD conversion and archive handling
src/electron-app/       Optional desktop wrapper
aurora-scripts/         Lua script that runs inside Aurora on the console
scripts/                Build and deploy tooling
docs/                   Documentation and the project page
```
