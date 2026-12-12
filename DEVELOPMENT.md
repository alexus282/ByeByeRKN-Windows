# Development notes

Architecture, known pitfalls and the roadmap for the Windows port. The user-facing documentation is
in [README.md](README.md).

## Upstream

- Android app: <https://github.com/alexus282/ByeByeRKN> — the reference for the connection ladder,
  obfuscation presets and WARP registration.
- Tunnel core: `github.com/amnezia-vpn/amneziawg-go`. The current branch uses v1.0.4; the v3.1 tags
  live under the separate `/v3` module path and are the next upgrade.
- `catalog/warp.json` and `catalog/warp.json.sig` are copies from the Android repository. Update
  both together; `.gitattributes` keeps LF line endings because the signature covers the exact
  bytes. At runtime a newer signed copy is downloaded and cached in the app data directory.
- UI: `gioui.org`, no CGO and no WebView2.
- Go 1.26+ is required; `build.ps1` uses `go` from PATH, with the local dev path as a fallback.

Version lives in [VERSION](VERSION) and is injected into both the app and Setup.exe by `build.ps1`.

## Packages

| Package | Purpose |
|---|---|
| `awg` | obfuscation presets, QUIC/STUN/DNS/SIP I1, UAPI and wg-quick lines |
| `catalog` | WARP endpoints and ports from the signed catalog |
| `probe` | real handshake probes and the parallel scanner |
| `warp` | device registration, WARP+, split ClientHello |
| `wintunnel` | Wintun adapter: addresses, MTU, DNS, routes, rollback, diagnostics |
| `store` | settings, WARP device and last-good route: `%AppData%` portable, `%ProgramData%` service |
| `engine` | search ladder, UAPI/IpcGet, trace, stall detector |
| `ui` | Gio window: home, settings, log, dialogs, tray icon |
| `i18n` | embedded English/Persian catalogs, per-user language and Gio locale |
| `control` | JSON-over-named-pipe protocol, service-side server, window-side client |
| `winsvc` | SCM host: start/stop the server, wait for Stop/Shutdown |
| `install` | files, service, ACL, shortcuts, uninstall entry |
| `cmd/setup` | Gio installer wizard and the one-file Setup.exe |
| `tray` | Win32 notification icon, menu, tooltips, WM_ENDSESSION |
| `instance` | one window per session; show and quit events |
| `winres` | icon and its source artwork |

## Architecture

The installed app is split in two processes:

- `ByeByeRKN.exe --service` runs as LocalSystem and owns `engine.Controller`, the store and the
  WARP account. It listens on `\\.\pipe\ByeByeRKN`.
- The window starts as the ordinary user, connects to the pipe and sends commands. It never touches
  the adapter, routes or the settings file.

The pipe is restricted to the installing user (SID is recorded by the installer), SYSTEM and
Administrators. Settings in `%ProgramData%\ByeByeRKN` get an explicit ACL for the same reason: they
contain the WARP private key.

If the pipe breaks (service update or crash recovery), `ui/backend.go` retries in the background and
notifies the window. Settings and account state are delivered in the hello message; engine events
are broadcast.

Portable mode still exists: without a reachable service, an elevated window hosts the engine itself
and uses `%AppData%\ByeByeRKN`.

## Things that bit us

1. **DAD on Wintun.** `172.16.0.2/32` stayed `Tentative`, so Windows returned `unreachable host` even
   after a successful handshake. `wintunnel.Configure` sets `dadtransmits=0 routerdiscovery=disabled`.
2. **Teardown order.** `engine.establish` calls `net.Teardown()` before `closeSessionLocked()`.
   Closing Wintun first makes `netsh` fail and leaves stale routes on a reused interface index.
3. **Routes.** Use `0.0.0.0/1` + `128.0.0.0/1` and `::/1` + `8000::/1`, interface metric 0. IPv6 MTU
   must stay at least 1280.
4. **Telegram probe removed.** It added seconds to every connection and declared working routes
   broken based on an approximate colo. Traffic through WARP (`warp=on`) is the only proof now.
5. **Server vs exit.** The card shows the real WARP endpoint separately from the approximate
   Cloudflare colo, so a city label is not mistaken for the server.
6. **No `SendMessage` from the Gio event loop.** Calls into the native window are asynchronous
   (`PostMessage`, `ShowWindowAsync`) or run on another goroutine; Gio waits for its event handler.
7. **Glow.** Gio has no radial gradient and its stroker left streaks; the halo is a precomputed image
   and arcs are filled outlines. Screens are rendered headlessly in tests.
8. **Installer files in use.** Install closes the window and stops the service before copying.
   Uninstall removes only known files. If the running image is locked, it is renamed
   into a unique temporary directory and queued for deletion on reboot. Never queue
   the original path, which could be reused by an immediate reinstall.
9. **Setup elevation.** Setup.exe has an icon-only resource and relaunches itself with `--elevated`
   instead of a `requireAdministrator` manifest, so its tests can run unelevated.
10. **Service restart.** The window's remote backend reconnects to the pipe and shows
    "Служба ByeByeRKN остановилась. Переподключаюсь…" while retrying.

## Windows release notifications

The window checks the Windows repository's `releases/latest` redirect on launch.
Publish a regular GitHub release with a tag such as `v0.2.0` matching `VERSION`.
A pushed tag or an Actions artifact alone does not publish a release. The checker
accepts only numeric major.minor.patch tags from this repository and caches successful
results for 24 hours in `%AppData%\ByeByeRKN\updates.json`. A manual check bypasses
the cache. The browser always opens the fixed GitHub URL. The service never fetches
or runs a Windows update. The signed endpoint catalog has its own update path.

## Testing

See the [Windows 0.2.0 field test guide](docs/TESTING.ru.md) for the manual test matrix and bug report template.

### Localization

The Russian presentation strings are catalog keys in `i18n/en.json` and `i18n/fa.json`.
Keep both catalogs in sync and preserve `fmt` directives in the same order. UI labels,
native dialogs and tray output call `i18n.T` at their presentation boundaries. Formatted
service messages are matched against catalog templates, including nested errors; the
service keeps its original strings so different clients can display their own language.
Do not translate exported configurations, protocol fields, paths or saved settings.

Interactive entry points call `i18n.Load`: `--lang=ru|en|fa` overrides the launch, then
`%AppData%\ByeByeRKN\language` is consulted, then the Windows UI language (English fallback).
Language selection belongs to the user rather than the shared tunnel settings. Persian
uses Gio's RTL locale, Segoe UI with Tahoma fallback, and LTR editors for addresses/paths.
Latin technical runs in Persian labels are isolated to preserve endpoint and ratio order.

`i18n` tests check source coverage, matching catalog keys and format directives, formatted
events and preference precedence. Localized UI/setup tests render English and Persian,
including minimum window sizes. Set `BBR_SCREENSHOTS` to inspect their PNG output.

### Commands

```powershell
go vet ./...
go test ./... -count=1
```

The race detector needs CGO and a C toolchain; the project deliberately builds without CGO, so
race runs are done separately on a machine that has one.

Network code is tested against a fake command runner, so no administrator rights are needed. The
real tunnel must be checked manually as administrator: connect, trace, MTU fallback, Telegram,
tray, close-to-tray, exit, Windows shutdown.

The control tests use a real named pipe with a unique name; UI and installer tests render through
Gio's headless backend and skip when no GPU is available.

## Roadmap

1. Verify Setup.exe, service registration and uninstall on a clean VM.
2. Upgrade to `github.com/amnezia-vpn/amneziawg-go/v3` (v3.1.20261116, or 20260814 to match the
   Android bundle) and test the real tunnel.
3. MASQUE as an alternative transport when AmneziaWG exits are restricted.
4. Code signing for Setup.exe and ByeByeRKN.exe.
5. Per-app split tunneling and richer exit monitoring, following the Android app.
