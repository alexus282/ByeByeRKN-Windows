<p align="center"><img src="docs/readme.webp" width="240" alt="ByeByeRKN"></p>

<h1 align="center">ByeByeRKN for Windows</h1>

<p align="center"><a href="README.md">Русский</a> · <b>English</b> · <a href="README.fa.md">فارسی</a></p>

<p align="center">
  <a href="https://github.com/alexus282/ByeByeRKN-Windows/releases/latest"><img src="https://img.shields.io/github/v/release/alexus282/ByeByeRKN-Windows?color=blue" alt="release"></a>
  <a href="https://github.com/alexus282/ByeByeRKN-Windows/releases"><img src="https://img.shields.io/github/downloads/alexus282/ByeByeRKN-Windows/total?color=brightgreen" alt="downloads"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/alexus282/ByeByeRKN-Windows?color=orange" alt="license"></a>
</p>

<p align="center"><b>0.2.0 — in development</b>. Windows port of the <a href="https://github.com/alexus282/ByeByeRKN">ByeByeRKN Android app</a>.</p>

<p align="center"><a href="https://github.com/alexus282/ByeByeRKN-Windows/releases/latest"><b>Download the latest published installer</b></a> · Windows 10/11 x64 · One UAC prompt during installation</p>

A Cloudflare WARP client using AmneziaWG, with a desktop window, tray icon and Windows service.
Written in Go; tunnel core: `github.com/amnezia-vpn/amneziawg-go`; UI: `gioui.org` (custom rendering, D3D11, no CGO). The design follows the Android app's Amnezia style: dark surfaces, cyan accents, a glowing connection ring, settings cards and bottom navigation.

![Home](docs/screenshots/home-connected.png)
![Settings](docs/screenshots/settings.png)
![Setup](docs/screenshots/setup-form.png)

Screenshots may show the Russian interface. Version 0.2.0 adds Russian, English and Persian. The initial language follows Windows and defaults to English for other languages. Choose a language from the dropdown at the top of Setup or under **Settings → Interface language** in the app. The selection is saved per user and shared by Setup and the app. You can also launch either executable with `--lang=ru`, `--lang=en` or `--lang=fa` for a temporary override.

## Features

- Registers WARP devices using the official client's API calls (`POST reg`, `PATCH reg/{id}`).
- Scans endpoints with real handshake probes and tries QUIC, STUN, LIGHT, DNS, SIP, HEAVY and NONE obfuscation in the same order as Android.
- Configures the Wintun adapter, addresses, MTU, DNS and routes. A separate route to the WARP endpoint uses the physical interface to prevent routing the tunnel through itself.
- Verifies real WARP traffic using `https://1.1.1.1/cdn-cgi/trace`. When several servers respond, it checks different subnets before retrying with smaller MTUs (1200 and 1100).
- Does not run additional Telegram probes. A route works when traffic passes through WARP; the approximate Cloudflare exit location (`colo`) is informational and does not affect the verdict.
- Shows the actual WARP endpoint separately from the approximate Cloudflare exit city and `colo` code.
- Monitors traffic counters and handshake age, reconnecting when the session stalls.
- Settings include obfuscation, DNS, a manual endpoint, QUIC SNI, a WARP+ key and auto-connect.
- **Copy configuration** exports the current session as wg-quick for another AmneziaWG client; **Save to file** uses the standard Windows file dialog.
- Tray menu: Connect/Disconnect, Open, Quit, with status in the tooltip. Closing the window hides it in the tray by default; change this in settings.
- Single instance: launching again shows the existing window.
- The Windows service owns the tunnel, so the installed app runs **without administrator privileges**.
- Portable mode: without a service, an app launched as administrator manages the tunnel directly.

Not available yet: MASQUE, per-app split tunneling, exit quality monitoring.

## Installation

Run `ByeByeRKN-Setup.exe` and approve UAC once. Setup offers:

- **Installation folder**: `%ProgramFiles%\ByeByeRKN` by default, or select another with **Browse…**. Updates reuse the previous location.
- **Start menu shortcut**: enabled by default, for all users.
- **Desktop shortcut**: disabled by default.
- **Launch at Windows sign-in**: disabled by default; VPN connects if auto-connect is enabled in the app.
- **Launch after installation**: enabled by default.

Setup stops the old service and closes the running window, copies `ByeByeRKN.exe` and `wintun.dll`, migrates settings from `%AppData%\ByeByeRKN` to `%ProgramData%\ByeByeRKN` if the destination is empty, creates the automatic `ByeByeRKN` service (LocalSystem), chosen shortcuts and a Programs and Features entry.

The service appears in `services.msc`. Logs: `%ProgramData%\ByeByeRKN\service.log` and `service-error.log`. Uninstall through Programs and Features; this stops the service, removes routes and deletes settings and the WARP account.

The same operations without the wizard:

```powershell
.\ByeByeRKN.exe --install --dir "D:\Apps\ByeByeRKN" --desktop
.\ByeByeRKN.exe --install --no-start-menu --autostart
.\ByeByeRKN.exe --uninstall
```

On first install, `--install` creates a Start menu shortcut. Upgrades keep previous settings. To override them, use `--dir`, `--start-menu` / `--no-start-menu`, `--desktop` / `--no-desktop` and `--autostart` / `--no-autostart`. `--quiet` suppresses prompts and reports errors through the exit code.

## Updates

At startup the window checks GitHub for the latest public Windows release and caches the result for 24 hours. Click the update notice on Home to open the release page. Under **Settings → About**, use **Check for updates** or **Open on GitHub** at any time. If GitHub is unreachable, the VPN keeps working.

Download and run `ByeByeRKN-Setup.exe` over the existing installation. No uninstall is needed. Setup restores the installation folder, Start menu and desktop shortcuts, launch at sign-in and launch after installation. When upgrading from 0.1.0, Setup checks existing shortcuts for the first three boxes. Launch after installation defaults to on because 0.1.0 did not store that choice.

## If you cannot connect

Home and the tray show which step failed. The app distinguishes WARP registration issues, DNS errors, adapter and routing problems in Windows, servers that do not respond and failed traffic checks. See the log for details. If a manually selected server does not respond, check the address and port (1–65535) or select Auto. This failure preserves your WARP registration.

## Switching nodes

With automatic server selection, the app connects to the first node that passes the WARP traffic check. Choose **Find another node** below the traffic counters to try up to four other IP addresses. The VPN disconnects during the search. If none work, the app tries to reconnect to the previous server. A new IP may still lead to the same Cloudflare city.

## Requirements

- Windows 10/11 x64.
- Administrator privileges for installation; the installed window does not need them.
- `wintun.dll` beside the executable (copied automatically by the build and installer).

## Building

```powershell
.\build.ps1
```

Output:

```text
dist\ByeByeRKN.exe
dist\wintun.dll
dist\ByeByeRKN-Setup.exe
```

The script reads `VERSION`, builds the app and a single-file installer, embedding the app and DLL in `cmd\setup\payload`. Requires Go 1.26.10 or newer in PATH; the script also checks `C:\android\go\bin\go.exe`.

Manual build:

```powershell
go build -trimpath -ldflags "-H windowsgui -s -w" -o dist\ByeByeRKN.exe .
copy wintun\amd64\wintun.dll dist\
```

The window icon and manifest are embedded in `ui\rsrc_windows_amd64.syso`. Regenerate resources:

```powershell
python make_icon.py
go run github.com/akavel/rsrc@v0.10.2 -ico winres\app.ico -manifest app.manifest -o ui\rsrc_windows_amd64.syso
go run github.com/akavel/rsrc@v0.10.2 -ico winres\app.ico -o cmd\setup\rsrc_windows_amd64.syso
```

## Tests

```powershell
go vet ./...
go test ./... -count=1
```

Network integration is tested with a fake command runner, without administrator privileges. Real tunnel operation is checked manually as administrator. `ui/ui_test.go` and `cmd/setup/ui_test.go` render screens through Gio's headless backend. To save PNGs:

```powershell
$env:BBR_SCREENSHOTS="$env:TEMP\bbr"; go test ./ui/ ./cmd/setup/
```

Rendering tests skip if no GPU is available.

## Structure

| Package | Purpose |
|---|---|
| `awg` | Obfuscation presets and I1 packets (QUIC/STUN/DNS/SIP) |
| `catalog` | WARP addresses and ports, signed repository catalog |
| `probe` | Handshake probes and parallel endpoint scanner |
| `warp` | Device registration, WARP+, split ClientHello |
| `wintunnel` | netsh/PowerShell: addresses, MTU, DNS, routes, rollback |
| `engine` | Search, connection, traffic verification and monitoring |
| `store` | Settings and last working route: `%AppData%` portable, `%ProgramData%` service |
| `i18n` | English/Persian catalogs and per-user language preference |
| `ui` | Gio window: home, settings, log, dialogs |
| `control` | JSON over named pipe: service server and window client |
| `winsvc` | SCM commands, server startup and shutdown |
| `install` | Files, service, ACL, shortcuts and uninstall registration |
| `cmd/setup` | Gio wizard and single-file Setup.exe |
| `tray` | Notification-area icon and menu, session shutdown |
| `instance` | Single instance, show-window and quit-for-uninstall events |
| `winres` | Icon and source artwork |
| `wintun` | Official `wintun.dll` and its license |

## How it works

The automatic `ByeByeRKN` service (LocalSystem) owns the engine, settings and WARP account. The window runs as an ordinary user and communicates over `\\.\pipe\ByeByeRKN`: commands `connect`, `disconnect`, `settings`, `export`, `warp-plus`, `forget-server`, `reset-account`; responses `status`, `traffic`, `log`, `settings`, `account`. Only the installing user, SYSTEM and administrators can access the pipe.

After a service restart (update or crash recovery), the window reconnects automatically. Service settings live in the protected `%ProgramData%\ByeByeRKN` folder; portable mode uses `%AppData%\ByeByeRKN`.

## Routing notes

The app adds `0.0.0.0/1`, `128.0.0.0/1`, `::/1` and `8000::/1` through its adapter and removes them on disconnect, tray exit and Windows session shutdown. These `/1` pairs cover all addresses and take priority over another VPN's default route. Forcefully killing the tunnel process prevents cleanup. Remove stale routes manually:

```powershell
netsh interface ipv4 delete route 0.0.0.0/1 ByeByeRKN
netsh interface ipv4 delete route 128.0.0.0/1 ByeByeRKN
netsh interface ipv6 delete route ::/1 ByeByeRKN
netsh interface ipv6 delete route 8000::/1 ByeByeRKN
netsh interface ipv4 set dnsservers name=ByeByeRKN source=dhcp
netsh interface ipv6 set dnsservers name=ByeByeRKN source=dhcp
```

## Current limitations

- **No MASQUE.** There is no alternative transport if AmneziaWG exits stop working.
- **Unsigned executables.** SmartScreen may show a warning.
- **One service per machine.** Settings and the WARP account are shared; window access is limited to the installing user (SID stored in `%ProgramData%\ByeByeRKN\client.sid`).
- **AmneziaWG 3.1 is not enabled.** The app uses `amneziawg-go` v1.0.4 with parameters sufficient for Cloudflare WARP. Migration to `/v3` is planned.
- Forceful process termination prevents route cleanup. The service handles Stop/Shutdown, but cannot handle `TerminateProcess`.

## Development

Architecture, known pitfalls and plans: [DEVELOPMENT.md](DEVELOPMENT.md). Version history: [CHANGELOG.md](CHANGELOG.md). Version 0.2.0 is still being prepared; download links point to the latest published release.

## License

[Apache License 2.0](LICENSE). `wintun.dll` has its own license; see [wintun/LICENSE.txt](wintun/LICENSE.txt). This project is not affiliated with Cloudflare; WARP is a Cloudflare, Inc. service.
