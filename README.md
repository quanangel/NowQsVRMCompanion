<p align="center">
  <img src="frontend/public/nowqs-logo.svg" width="96" alt="NowQs logo" />
</p>

<h1 align="center">NowQsVRMCompanion</h1>

<p align="center">
  A desktop companion Agent with VRM avatar support — Windows / Linux / macOS:<br/>
  desktop pet + local/cloud LLM + voice + plugin/skill ecosystem
</p>

<p align="center">
  English | <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/version-v0.113-blue?style=flat-square" alt="Version" />
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey?style=flat-square" alt="Platform" />
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Vue-3-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white" alt="Vue" />
  <img src="https://img.shields.io/badge/Wails-v3%20beta.34-red?style=flat-square" alt="Wails" />
  <img src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square" alt="License" />
</p>

---

NowQsVRMCompanion puts a living 3D character on your desktop: she breathes, blinks, and dozes on standby, follows your mouse with her gaze, and talks with you through a local or cloud LLM — with voice, emotion, and an extensible plugin/skill ecosystem. The window is transparent and always-on-top, and mouse input over transparent areas passes through to whatever is underneath, so only the visible avatar and visible controls respond and she stays out of your way while you work.

## ✨ Features

- **3D VRM avatar** — Transparent, borderless, always-on-top window with drag-to-position and automatic click-through on transparent areas (only visible model pixels and visible toolbar/bubble/toast controls receive the mouse), plus a full-window click-through toggle (`Ctrl+Alt+T`); idle breathing/blinking/dozing and mouse-following gaze; emotion tags emitted by the model drive facial expressions, and vowel mouth shapes are estimated from audio formants while speaking; optional `.vrma` motion clips can replace the built-in nod/shake/wave/cheer or provide `idle.vrma` as the ambient standby loop; drop any `.vrm` model into the `models` directory to use it.
- **Dual-channel LLM** — [Ollama](https://ollama.com) (local) and any OpenAI-compatible endpoint (cloud), switchable at runtime with automatic fallback; the **"Local only" privacy lock** confines all traffic to the local channel; streaming replies, web-search augmentation, and tool calling (plugin commands can be exposed to the model as LLM tools).
- **Chat** — Multi-session history, Markdown rendering, image attachments, personas, command palette (`Ctrl+Shift+Space`), and `/` slash commands.
- **Voice** — TTS: system voices (Windows SAPI / macOS `say` / Linux `espeak-ng`), OpenAI-compatible endpoints, or VOICEVOX; ASR: Windows SAPI or cloud Whisper (all platforms); global voice-input hotkey.
- **Bilingual UI (Chinese/English)** — Frontend, Go host, tray, plugin-host messages, and plugin manifests all support live Chinese/English switching (follows the system by default); light/dark themes.
- **Plugin repository** — Out-of-process sidecars in any language, communicating over NDJSON JSON-RPC on stdio; commands, toolbar buttons, config schemas (secrets encrypted at rest), event hooks, plugin-scoped global shortcuts, LLM tools, and sandboxed UI panels; bilingual manifests and an optional `platforms` gate. Plugin management offers a two-tab **Plugin Market + Installed** UI with official/custom market sources, per-source caching with offline fallback, one-click install/update/uninstall (uninstall keeps config and plugin data), zip installation, and zip-slip protection; install/update/uninstall hot-reloads without restarting the app (only the target plugin runtime is stopped and replaced while other running plugins keep running; after an update open panels reload automatically and the settings window keeps unsaved input; uninstall closes its windows and keeps config and plugin data), and the Plugin Manager scrolls only the plugin list area with tabs, toolbars and the status bar fixed. See the plugin repository [NowQsVRMCompanionPlugin](https://github.com/quanangel/NowQsVRMCompanionPlugin).
- **Skills** — Plain-text `SKILL.md` playbooks injected into the prompt on demand; built-in `find-skills`, `image-prompt`, `web-search`, and `notes-todo`. See [SKILLS.md](SKILLS.md).
- **Plugin ecosystem** — The official plugin repository (9 index entries = 8 plugins + 1 scaffold) is actively maintained: `nowqs.screen` 1.24.1 (screenshot/sticky-image/offline OCR/screen translation/screen recording + editor; full feature set on Windows, core pipeline of screenshot/annotation/OCR/translation/recording ported to Linux, capture core chain of screenshot/annotation/pinning/OCR/translation/image search ported to macOS with Screen Recording permission required on first use; camera/key-press overlay/scrolling capture and macOS recording still to be ported), `nowqs.audiostation` 1.2.5 (Synology Audio Station and local music player), `nowqs.newsnow` 1.0.31 (52-source real-time trending news reader, all with built-in direct fetchers), `nowqs.videofactory` 1.2.4 (cross-platform batch video conversion and quality-safe compression with FFmpeg auto-detection/download verification), `nowqs.notes` 2.0.0 (Markdown notes), `nowqs.todos` 1.0.0 (todo lists), `nowqs.reminders` 1.0.0 (timed reminders), `demo.echo` 0.5.1 (minimal echo demo), and `plugin-template` 1.0.1. They are not bundled or auto-seeded; install them with one click in **Plugin Manager → Plugin Market** (the official index is provided by the plugin repository's `market/index.json`), or via zip install/manual copy to the user plugin directory in **Installed**. The examples are Node.js sidecars, so install Node.js first (the deb package declares it via `recommends`, so apt installs it by default).
- **Multi-window & hotkeys** — Chat, settings, command palette, translation window, clipboard translation, plugin panels, and the management window are all reachable via global hotkeys.
- **Privacy by design** — API keys encrypted at rest (Windows DPAPI; AES-256-GCM with a per-user `0600` key file on Linux/macOS); explicit plugin permissions; the key-press overlay shown during screen recording is display-only and never written to disk.

## 🚀 Quick Start (Build from Source)

Prerequisites (all platforms): [Go](https://go.dev) 1.26+, [Node.js](https://nodejs.org) 18+ (npm), [Wails v3 CLI](https://v3.wails.io) (beta.34).

Platform-specific dependencies:

- **Windows 10/11 x64** — WebView2 Runtime (preinstalled on most systems).
- **Linux x64** — GTK4 + WebKitGTK 6.0 development packages (Debian/Ubuntu: `sudo apt install libgtk-4-dev libwebkitgtk-6.0-dev`) and a C compiler (gcc/clang). Optional: `espeak-ng` (system voice), `wl-clipboard` / `xclip` / `xsel` (clipboard read); the `nowqs.screen` plugin additionally needs `ffmpeg`, `tesseract-ocr` (OCR), `zenity` (save dialogs), etc., installed as needed.
  - **Legacy GTK3 + WebKit2GTK 4.0 systems** (e.g., Debian 10 buster armhf):
    - Install `libgtk-3-dev libwebkit2gtk-4.0-dev libsoup2.4-dev` and build with `./scripts/build-linux-gtk3.sh` (`-tags production,gtk3`).
    - The script generates temporary pkg-config aliases (`webkit2gtk-4.1` → `4.0`, `libsoup-3.0` → `2.4`) and only patches the local Wails beta.34 module cache to accommodate WebKitGTK 2.38 API and 32-bit ABI differences (including decoding RPC request bodies from the `x-wails-body-b64` request header, paired with `frontend/src/wailsTransport.ts`, because WebKitGTK < 2.40 cannot read custom-protocol POST bodies); `go.mod` / `go.sum` stay untouched.
    - The frontend pins `three@0.137.0` (the last version that keeps the WebGL1 bone-matrix uniform fallback), so 3D models render on WebKitGTK 2.38 (WebGL1-only, without `OES_texture_float`) as well as on modern WebGL2 WebViews.
    - Under X11, transparent window backgrounds require a running compositor (e.g., on LXDE/Openbox install `xcompmgr` and add `@xcompmgr -n` to `~/.config/lxsession/LXDE/autostart`); without a compositor, the X server keeps the window opaque.
- **macOS 12+** — Xcode Command Line Tools (`xcode-select --install`). System voice (`say`) and clipboard (`pbpaste`) are built in. `nowqs.screen` uses built-in `screencapture`/`osascript`/`pbcopy`/`open`; on first capture enable NowQsVRMCompanion in System Settings → Privacy & Security → Screen Recording and restart the app.

```bash
# Install frontend dependencies
cd frontend && npm install && cd ..

# Development mode (hot reload)
wails3 dev

# Production build → bin/NowQsVRMCompanion(.exe)
wails3 build

# Optional: portable zip → dist/NowQsVRMCompanion-portable.zip
wails3 task package:portable
```

Regenerate frontend bindings after changing exported Go methods:

```bash
wails3 generate bindings -clean=true -ts -i
```

## 📖 Running

Run `bin/NowQsVRMCompanion.exe` (Windows) or `bin/NowQsVRMCompanion` (Linux/macOS). On first launch, the data directory is created automatically:

```text
%APPDATA%\NowQsVRMCompanion\
├── config.json     # Settings (API keys encrypted at rest)
├── sessions.json   # Multi-session chat history
├── models\         # .vrm models
├── motions\        # .vrma motion clips (nod/shake/wave/cheer override built-ins; idle.vrma = ambient loop)
├── plugins\        # Plugins (see PLUGINS.md in the plugin repository)
└── skills\         # Skills (see SKILLS.md)
```

On Linux the directory is `~/.config/NowQsVRMCompanion/`; on macOS it is `~/Library/Application Support/NowQsVRMCompanion/`.

Optional: place `.vrma` motion clips in the `motions/` directory (open it via **Settings → Avatar → Motions folder**). `idle.vrma` plays as the ambient standby loop (procedural idle is used when it is absent); triggered motions cross-fade over it and fade back when finished. Files named `nod.vrma`, `shake.vrma`, `wave.vrma`, or `cheer.vrma` replace the corresponding built-in motions; other filenames are exposed to the model as `[motion:name]` (the system prompt lists up to the first 8 custom motions; names must be ≤48 characters and contain no square brackets), and can be click-tested from the settings list.

Default global hotkeys (editable in **Settings → Shortcuts**):

| Hotkey | Action |
|--------|--------|
| `Ctrl+Shift+Space` | Command palette |
| `Ctrl+Alt+C` | Chat window |
| `Ctrl+Alt+H` | Show/hide avatar |
| `Ctrl+Alt+S` | Settings |
| `Ctrl+Alt+F` | Translation window |
| `Ctrl+Alt+X` | Clipboard translation |
| `Ctrl+Alt+T` | Toggle full-window click-through |
| `Ctrl+Alt+V` | Voice input |

Language (`Follow system / 中文 / English`) and theme (`Light / Dark`) can be switched in **Settings → General**; changes take effect immediately across all windows, the tray, and plugin-host messages, with no restart required.

**Mouse interaction** — Transparent areas of the main window do not intercept the mouse, so clicks and wheel events reach the window underneath; visible model areas react to clicks and can be dragged to move the window, while toolbar buttons, bubbles, and toasts remain clickable. Use `Ctrl+Alt+T` or the tray menu to turn on full-window click-through when you want the whole window to ignore the mouse. Hovering over transparent areas is not delivered to the main window either, but gaze following still reads the global cursor position.

## 📦 Packaging

Run `wails3 build` first, then run packaging tasks via `wails3 task …` (or `task …` if go-task is installed). `wails3 task package` dispatches to the packaging task for the current platform.

> **Note: packaging tasks for each platform must run on that platform.** Linux/macOS tasks use Unix shell commands (`mkdir -p`, `cp`, etc.) and will fail on Windows. To build Linux packages on a Windows machine, use WSL2 (with the build dependencies installed inside WSL).

### Windows

| Format | Command | Artifact | Status |
|--------|---------|----------|--------|
| Portable zip | `wails3 task package:portable` | `dist/NowQsVRMCompanion-portable.zip` (exe + icon + README.txt) | ✅ Verified |
| NSIS installer | `wails3 task windows:package` | `bin/NowQsVRMCompanion-amd64-installer.exe` | 🚧 Unverified |
| MSIX | `wails3 task windows:package FORMAT=msix` | `bin/NowQsVRMCompanion-amd64.msix` | 🚧 Unverified |

- NSIS requires `makensis` on PATH (`winget install NSIS.NSIS`); the WebView2 bootstrapper is generated automatically; pass `INSTALL_SCOPE=user` for a per-user install.
- MSIX requires a one-time installation of the packaging tools: `wails3 task install:msix:tools`.

### Linux

```bash
wails3 task linux:package           # AppImage + .deb + .rpm + Arch package
# Or individually:
wails3 task linux:create:appimage
wails3 task linux:create:deb
wails3 task linux:create:rpm
wails3 task linux:create:aur
```

Artifacts are written to `bin/`; deb/rpm metadata lives in `build/linux/nfpm/nfpm.yaml`. Install the native build dependencies listed above before building. Builds have been verified in WSL2 (all four formats produced: deb/rpm/Arch/AppImage); the Linux `.deb` has been installed and run on a real desktop (Ubuntu Wayland), and the GTK3 `.deb` has been built, installed and verified on a Debian 10 armhf (TinkerBoard) desktop; rpm/Arch packages and AppImage have not yet been run on real hardware (AppImage has only been checked by unpacking and validating the embedded binaries).

GTK3 binaries: build the frontend first (`cd frontend && npm ci && npm run build`), then run `./scripts/build-linux-gtk3.sh`; the default `nfpm.yaml` dependencies target GTK4/WebKitGTK 6.0, so a GTK3 `.deb` needs to declare `libgtk-3-0` + `libwebkit2gtk-4.0-37` (Debian 10) or `libwebkit2gtk-4.1-0` instead.

### macOS

```bash
wails3 task darwin:package             # bin/NowQsVRMCompanion.app (adhoc signed)
wails3 task darwin:package:dmg         # Styled .dmg (assets in build/darwin/)
wails3 task darwin:package:universal   # Universal .app (arm64 + amd64)
```

Formal distribution requires Developer ID signing: `wails3 task darwin:sign` / `darwin:sign:notarize` (configured via `wails3 setup`). Not yet verified for release.

### Releases

Releases follow the Gitea push-mirror → GitHub flow: create a `v*` tag locally and push it to Gitea (`git tag -a v0.113.1 -m "..." && git push origin v0.113.1`). Before tagging, add `release-notes/vX.Y.Z.json` with the bilingual (`zh` / `en`) notes; it is the single source for both the GitHub Release body and the `latest.json` update manifest. Once Gitea mirrors the tag to GitHub, `.github/workflows/release.yml` builds Windows / Linux / macOS artifacts, generates `latest.json` with sizes and SHA-256 hashes from the artifacts, and creates the GitHub Release, uploading the exe, portable zip, four Linux formats, the universal macOS zip (`NowQsVRMCompanion-macos-universal.zip`, ad-hoc signed) and `latest.json`. The TinkerBoard armhf GTK3 `.deb` is built on the target device and uploaded manually as a Release asset. CI builds and tests run via `.github/workflows/build.yml` on push/PR.

In-app updates live under **Settings → About → Software update**. The app reads `https://github.com/quanangel/NowQsVRMCompanion/releases/latest/download/latest.json`, checks at most once every 24 hours on startup (enabled by default, can be turned off), and always supports manual checks. Windows portable exe, macOS `.app` and Linux AppImage (plus user-writable bare binaries) download and verify size + SHA-256, then replace the app through a helper process after exit and restart, keeping a `.old` backup and rolling back on failure. Linux `.deb` / `.rpm` / `.pkg.tar.zst` and armhf `.deb` are downloaded and verified only; the app shows the install command and guides manual installation without privilege escalation. On macOS the UI warns that ad-hoc signature changes may require re-granting Screen Recording permission.

## 🖥️ Platform Support

| Capability | Windows | Linux | macOS |
|------------|---------|-------|-------|
| VRM avatar, chat, LLM, plugins, skills, i18n | ✅ | ✅ | ✅ |
| System voice | SAPI | `espeak-ng` (install required) | `say` (built in) |
| Local speech recognition | SAPI | — (use cloud Whisper) | — (use cloud Whisper) |
| Clipboard read | ✅ | `wl-clipboard`/`xclip`/`xsel` (install required) | `pbpaste` (built in) |
| Gaze follow / idle dozing | ✅ | ✅ X11 (cgo builds; degraded on Wayland/non-cgo) | Disabled (degraded) |
| Screen capture/recording/OCR plugin (`nowqs.screen`) | ✅ | ✅ Core pipeline (screenshot/annotation/OCR/translation/recording; camera/key-press overlay/scrolling capture pending port) | ✅ Capture core chain (screenshot/annotation/pinning/OCR/translation/image search; recording/camera/scrolling capture pending port; Screen Recording permission required on first use) |
| API key storage | DPAPI | AES-GCM key file | AES-GCM key file |
| Launch at login | Registry Run | XDG `.desktop` | LaunchAgent |
| In-app update | ✅ Portable exe (auto replace + restart) | ✅ AppImage / writable binary auto replace; `.deb` / `.rpm` / Arch package download + manual install | ✅ `.app` auto replace + restart (ad-hoc signature warning) |

CI workflows: `.github/workflows/build.yml` runs the three-platform build + test matrix on push/PR; `.github/workflows/release.yml` builds and publishes a GitHub Release when a `v*` tag is pushed. Linux/macOS support is new (v0.106+); bug reports are welcome.

## 🧩 Plugins and Skills

Plugins are standalone executables supervised by the host (Go / Rust / Node / Python / …): crash isolation, permission gating, idle reclamation (or `keepAlive` to stay resident), and a 16 MB limit per JSON-RPC line. Start from `plugin-template` in the plugin repository, or read the full [PLUGINS.md](https://github.com/quanangel/NowQsVRMCompanionPlugin/blob/main/PLUGINS.md) guide in the plugin repository.

Plugin management provides a two-tab **Plugin Market + Installed** window: the market reads the official index from the plugin repository's `market/index.json` by default and supports custom market sources with per-source caching and offline fallback; the Installed tab can check for updates, update, uninstall (keeping config and `plugin-data`), and install from zip.

## 🗂️ Project Structure

```text
NowQsVRMCompanion/
├── main.go                 # Composition root: config, services, windows, tray, lifecycle wiring
├── embeds.go               # All go:embed declarations, injected into domain packages via constructors
├── internal/
│   ├── platform/           # Platform glue: process, autostart, transparency, transparent-area click-through/hit region, gaze/idle, logging
│   ├── plugin/             # Plugin discovery, lifecycle, RPC, manifests, zip install
│   ├── window/             # Windows, panels, plugin sub-pages, window behavior
│   ├── shortcut/           # Global shortcuts (incl. Wayland portal retry)
│   ├── agent/              # LLM service facade exposed to the frontend
│   ├── config/ session/ skill/ voice/ search/ websearch/ clipboard/
│   └── zipx/               # Shared zip read/extract for plugins/skills (safety limits)
├── i18n/ llm/ secrets/ settings/   # Shared infrastructure packages
├── frontend/               # Vue 3 + TypeScript UI and generated bindings
├── examples/               # Skill authoring template (plugin examples live in NowQsVRMCompanionPlugin)
└── builtin-skills/         # Built-in skills
```

Domain package dependencies remain unidirectional (`agent → plugin → {window, shortcut}`); cross-domain hooks are injected by `main.go` as package-level functions and never become exported binding methods. Services are defined in their owning domain packages, so generated bindings mirror the `internal/<domain>/` paths.

## 🔧 Tech Stack

- [Wails v3](https://v3.wails.io) (beta.34) + Go backend
- Vue 3 + TypeScript + vue-i18n frontend
- Three.js + [`@pixiv/three-vrm`](https://github.com/pixiv/three-vrm) rendering + `three-vrm-animation` (VRMA)
- Host, tray, and plugin-host messages share the Go `i18n` package
- Plugins are out-of-process Node (or any language) sidecars

## 📚 Documentation

- [PLUGINS.md](https://github.com/quanangel/NowQsVRMCompanionPlugin/blob/main/PLUGINS.md) — plugin manifest schema, RPC protocol, lifecycle, permissions (maintained in the `NowQsVRMCompanionPlugin` repository)
- [NowQsVRMCompanionPlugin README](https://github.com/quanangel/NowQsVRMCompanionPlugin/blob/main/README.md) ([简体中文](https://github.com/quanangel/NowQsVRMCompanionPlugin/blob/main/README.zh-CN.md)) — official plugins, installation, market index, UI theme/localization
- [SKILLS.md](SKILLS.md) — skill format and built-in skills
- [frontend/README.md](frontend/README.md) — frontend structure, window routing, themes/i18n

## 🗺️ Known Limitations

- Lip-sync estimates vowels from audio formants (not text/phoneme alignment); VRMA clips must be supplied by the user, and there is no motion recorder/editor yet; the system prompt lists up to the first 8 custom motions (others can still be triggered by exact `[motion:name]` tags).
- The Windows portable build and Linux `.deb` have been run and verified on real hardware; rpm/Arch packages and AppImage are only built/checked in WSL2 (AppImage has only been unpacked and checked, with no GUI smoke test yet); NSIS/MSIX and macOS packaging scaffolding are ready but unverified (see [Packaging](#-packaging)).
- Cloud channels require your own OpenAI-compatible endpoint and API key.
- On Linux: gaze follow and idle dozing work on X11 in cgo builds (verified on Debian 10 armhf GTK3) and degrade or are disabled on Wayland-only/non-cgo builds; on macOS they are disabled. `nowqs.screen` is partially ported on Linux (camera/key-press overlay/scrolling capture pending port); on macOS the capture core chain is ported (screenshot/annotation/pinning/OCR/translation/image search; enable Screen Recording in System Settings → Privacy & Security on first use), with recording/camera/scrolling capture pending port; macOS global hotkeys may require Accessibility permission in System Settings.
- A mobile build scaffold exists but is not a supported target.

## 📄 License

This project is licensed under the [Apache License 2.0](LICENSE). Third-party components (Wails v3, Vue 3, three.js and `@pixiv/three-vrm`) remain under their respective MIT licenses; VRM models, motions and plugins are provided by their respective authors.
