<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/icon-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="./assets/icon.png" />
    <img src="./assets/icon.png" alt="TailCarry icon" width="96" />
  </picture>
</p>

<h1 align="center">TailCarry</h1>

<p align="center">
  <strong>Cross-device clipboard sync, direct file transfer, and Tailscale toolbox for macOS &amp; Windows.</strong>
</p>

<p align="center">
  <strong>English</strong> | <a href="./README.zh-CN.md">简体中文</a>
</p>

---

**TailCarry** is a lightweight, pure-Go native desktop utility built on top of your existing [Tailscale](https://tailscale.com) network. No cloud relay servers, no Electron bloat (~17 MB), and zero manual pairing — every device in your tailnet connects directly over WireGuard.

## Showcase

### 1. Clipboard Sync & 20-Item History
Sync UTF-8 text and lossless PNG images (including Retina screenshots & copied image files) across macOS and Windows, with inline toggle, Auto/Manual mode, password-manager filtering, and per-stage latency stats.

<p align="center">
  <img src="./assets/screenshot-clipboard-en.png" alt="TailCarry Clipboard Sync & History" width="840" />
</p>

### 2. Direct P2P File Transfer
Pick an online tailnet peer, drag & drop one or multiple files, and stream directly with live progress bars, SHA-256 verification, and 1-click reveal in Finder / Explorer.

<p align="center">
  <img src="./assets/screenshot-files-en.png" alt="TailCarry Direct File Transfer" width="840" />
</p>

### 3. Network Check & 3D DERP Topology Globe
Built-in Tailscale diagnostics: interactive 3D DERP relay latency globe, UDP/NAT traversal check, device speed test, 1-click SSH, Tailscale Serve, Exit Node switching, and MagicDNS lookup.

<p align="center">
  <img src="./assets/screenshot-netcheck-en.png" alt="TailCarry Network Check & 3D DERP Globe" width="840" />
</p>

## Highlights

- **Clipboard Sync & 20-Item History**
  - Seamlessly syncs **UTF-8 text** and **PNG images** (including Retina screenshots and right-click copied image files) between macOS and Windows.
  - Inline **Enable Switch** and **Auto / Manual** mode toggle right in the header; supports 1-click push from the tray menu.
  - Automatically skips sensitive content marked by password managers (1Password, Bitwarden, etc.).
  - Retains the **latest 20 entries in memory** (never written to disk) with search, text/image filters, thumbnail previews, per-stage sync timing stats, and 1-click copy back to clipboard.
- **Standalone File Transfer**
  - Clean drag-and-drop transfer view — pick an online tailnet device, drop one or multiple files, and stream directly with live progress and SHA-256 verification.
  - Received files are saved to `~/Downloads/TailCarry/` with 1-click reveal in Finder / Explorer.
- **Devices & Tailscale Toolbox**
  - **Devices Overview**: view P2P/DERP status, batch ping latency, 1-click SSH terminal, and deep node WhoIs details.
  - **Network Check**: interactive 3D DERP latency globe, UDP/NAT diagnosis.
  - **Tailscale Serve**, **Exit Node** switching, and **MagicDNS** diagnostics.
- **Lightweight Native Desktop**
  - Powered by [MyGo](https://mygo.run) (Metal on macOS, Direct3D 11 on Windows) with zero CGO cross-compilation.
  - Built-in one-click auto-updater (with automatic macOS system proxy detection).

## Download

Grab the latest build from [GitHub Releases](https://github.com/xcuYao/TailCarry/releases/latest):

| Platform | File | Notes |
| --- | --- | --- |
| **macOS (Apple Silicon)** | `tailcarry-desktop-macos-arm64.dmg` | Drag `TailCarry.app` into `Applications` |
| **Windows (x64)** | `tailcarry-desktop-windows-amd64.exe` | Standalone executable, run directly |

> `tailcarry-desktop-darwin-arm64` and `checksums.txt` in Releases are used by the built-in one-click auto-updater.

## Quick Start

1. Make sure **Tailscale** is installed and connected on both your Mac and Windows machines.
2. Launch **TailCarry** on each device (listens on your Tailscale IP `:7799`, authenticated via Tailscale WhoIs).
3. In the **Clipboard** tab, toggle the switch ON — copy text or an image on one device and paste directly on the other.
4. Switch to the **Files** tab to drag and drop files directly to any ready device.

## Build from Source

Requires Go 1.24+:

```bash
# Run on current OS
make desktop

# Run tests with race detector
make test

# Build macOS (arm64) DMG & Windows (amd64) executable
make dist
```

## License

MIT
