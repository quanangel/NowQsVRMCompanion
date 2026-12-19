<p align="center">
  <img src="frontend/public/nowqs-logo.svg" width="96" alt="NowQs logo" />
</p>

<h1 align="center">NowQsVRMCompanion</h1>

<p align="center">
  A desktop companion agent with a VRM 3D avatar — for Windows, Linux and macOS:<br/>
  desktop pet + local/cloud LLM + voice + a plugin & skill ecosystem.
</p>

<p align="center">
  English | <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/version-v0.107-blue" alt="version" />
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey" alt="platform" />
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Vue-3-4FC08D?logo=vuedotjs&logoColor=white" alt="Vue" />
  <img src="https://img.shields.io/badge/Wails-v3%20beta.34-red" alt="Wails" />
</p>

---

NowQsVRMCompanion puts a living 3D character on your desktop: it idles, breathes, blinks, follows your cursor with its eyes, and talks with you through a local or cloud LLM — with voice, emotions, and an extensible plugin/skill ecosystem. Everything runs in a transparent, always-on-top, click-through-capable window that stays out of your way.

## ✨ Features

- **3D VRM avatar** — transparent frameless always-on-top window; drag to place, toggle click-through; idle breathing/blinking/nap; gaze follows the mouse; emotion tags in model output drive facial expressions; formant-based vowel lip-sync while speaking; optional `.vrma` motion clips override the built-in nod/shake/wave/cheer. Drop any `.vrm` model into the models folder.
- **Dual-channel LLM** — [Ollama](https://ollama.com) (local) and any OpenAI-compatible endpoint (cloud), switchable at runtime with fallback; a **"local only" privacy lock** pins all traffic to the local channel; streaming replies; web-search augmentation; tool calling (plugin commands are exposed as LLM tools).
- **Chat** — multi-session history, Markdown rendering, image attachments, personas, command palette (`Ctrl+Shift+Space`) and `/slash` commands.
- **Voice** — TTS via the system voice (Windows SAPI / macOS `say` / Linux `espeak-ng`), OpenAI-compatible or VOICEVOX; ASR via Windows SAPI or cloud Whisper (all platforms); global voice-input hotkey.
- **Bilingual UI (中文 / English)** — front end, Go host, tray, plugin host messages and plugin manifests all live-switch between Chinese and English (follows the system by default); light/dark themes.
- **Plugin ecosystem** — out-of-process sidecars in *any* language speaking NDJSON JSON-RPC over stdio: commands, toolbar buttons, config schemas (secrets encrypted at rest), event hooks, per-plugin global shortcuts, LLM tools, and sandboxed UI panels; bilingual manifests; optional `platforms` gating; zip install with zip-slip protection. See [PLUGINS.md](PLUGINS.md).
- **Skills** — plain-text `SKILL.md` playbooks injected into the prompt on demand; built-ins: `find-skills`, `image-prompt`, `web-search`, `notes-todo`. See [SKILLS.md](SKILLS.md).
- **Plugin repository** — Example plugins live in the companion repository [NowQsVRMCompanionPlugin](http://git.nowqs.top/NowQs/vrm-companion-plugin.git): screen capture / pinning / offline OCR / screen translation / screen recording with editor (`nowqs.screen`; full feature set on Windows, core capture/annotation/OCR/translate/recording chain ported to Linux, camera/cursor & keystroke overlays/scroll capture pending, unsupported on macOS), Markdown notes / todos / timed reminders (`nowqs.notes`), a minimal echo demo (`demo.echo`), and `plugin-template`. They are not bundled or auto-seeded; install them manually into the plugins directory (or via zip in Settings → Plugins). Examples are Node.js sidecars, so install Node.js first (the deb package recommends it, apt pulls it in by default).
- **Multi-window & hotkeys** — chat, settings, command palette, translate window, clipboard translate, plugin panels and managers, all reachable via global hotkeys.
- **Privacy by design** — API keys encrypted at rest (Windows DPAPI; AES-256-GCM with a per-user `0600` key file on Linux/macOS); per-plugin permission declarations; recording keystroke overlays are read-only and never written to disk.

## 🚀 Quick start (build from source)

Prerequisites (all platforms): [Go](https://go.dev) 1.26+, [Node.js](https://nodejs.org) 18+ (npm), the [Wails v3 CLI](https://v3.wails.io) (beta.34). Packaging tasks run via `wails3 task …` (standalone [go-task](https://taskfile.dev) optional).

Per-platform extras:

- **Windows 10/11 x64** — WebView2 runtime (preinstalled on most systems).
- **Linux x64** — GTK4 + WebKitGTK 6.0 dev packages (`sudo apt install libgtk-4-dev libwebkitgtk-6.0-dev` on Debian/Ubuntu); a C compiler (gcc/clang). Optional: `espeak-ng` (system TTS), `wl-clipboard` / `xclip` / `xsel` (clipboard read); the `nowqs.screen` plugin additionally uses `ffmpeg`, `tesseract-ocr` (OCR), `zenity` (save-as dialog) and similar tools as needed.
  - **Legacy GTK3 + WebKit2GTK 4.0 systems** (e.g. Debian 10 buster armhf): install `libgtk-3-dev libwebkit2gtk-4.0-dev libsoup2.4-dev` and build with `./scripts/build-linux-gtk3.sh` (`-tags production,gtk3`). The script creates temporary pkg-config aliases (`webkit2gtk-4.1` → `4.0`, `libsoup-3.0` → `2.4`) and patches only the local Wails beta.34 module cache for WebKitGTK 2.38 API/32-bit ABI differences (including decoding RPC request bodies from the `x-wails-body-b64` header, paired with `frontend/src/wailsTransport.ts`, because WebKitGTK < 2.40 cannot expose custom-scheme POST bodies); `go.mod` / `go.sum` stay unchanged. The frontend pins `three@0.137.0` (the last release with the WebGL1 uniform-bone skinning fallback), so 3D models also render on WebKitGTK 2.38 (WebGL1 only, no `OES_texture_float`) and on modern WebGL2 WebViews. A transparent window background on X11 requires a running compositing manager (e.g. `xcompmgr` on LXDE/Openbox: install `xcompmgr` and add `@xcompmgr -n` to `~/.config/lxsession/LXDE/autostart`); without one the X server keeps the window opaque.
- **macOS 12+** — Xcode Command Line Tools (`xcode-select --install`). System TTS (`say`) and clipboard (`pbpaste`) are built in.

```bash
# frontend dependencies
cd frontend && npm install && cd ..

# development mode (hot reload)
wails3 dev

# production build → bin/NowQsVRMCompanion(.exe)
wails3 build

# optional: portable zip → dist/NowQsVRMCompanion-portable.zip
wails3 task package:portable
```

After changing exported Go methods, regenerate the frontend bindings:

```bash
wails3 generate bindings -clean=true -ts -i
```

## 📖 Usage

Run `bin/NowQsVRMCompanion.exe` (Windows) or `bin/NowQsVRMCompanion` (Linux/macOS). On first launch the data directory is created automatically:

```
%APPDATA%\NowQsVRMCompanion\
├── config.json     # settings (API keys encrypted at rest)
├── sessions.json   # multi-session chat history
├── models\         # .vrm models
├── motions\        # .vrma animation clips (nod/shake/wave/cheer names replace built-ins)
├── plugins\        # plugins (see PLUGINS.md)
└── skills\         # skills (see SKILLS.md)
```

On Linux the directory is `~/.config/NowQsVRMCompanion/`; on macOS `~/Library/Application Support/NowQsVRMCompanion/`.

Optional: drop `.vrma` clips into `motions\` (or open it from Settings → Avatar). A file named `nod.vrma`, `shake.vrma`, `wave.vrma` or `cheer.vrma` replaces the built-in motion of the same name; other file names become available to the model as `[motion:name]` (up to 8 custom names are listed in the system prompt; names are limited to 48 characters and cannot contain brackets), and can be previewed from the settings list.

Default global hotkeys (rebindable in Settings → Shortcuts):

| Hotkey | Action |
|--------|--------|
| `Ctrl+Shift+Space` | Command palette |
| `Ctrl+Alt+C` | Chat window |
| `Ctrl+Alt+H` | Show / hide avatar |
| `Ctrl+Alt+S` | Settings |
| `Ctrl+Alt+F` | Translate window |
| `Ctrl+Alt+X` | Translate clipboard |
| `Ctrl+Alt+T` | Toggle click-through |
| `Ctrl+Alt+V` | Voice input |

Language (`Follow system / 中文 / English`) and theme (`Light / Dark`) live in **Settings → General**; switching applies instantly to every window, the tray and plugin host messages — no restart.

## 📦 Packaging

Build first (`wails3 build`), then run the packaging tasks via `wails3 task …` (plain `task …` also works with go-task installed). `wails3 task package` dispatches to the current platform's packaging task.

> **Run each platform's tasks on that platform.** The Linux/macOS tasks use Unix shell commands (`mkdir -p`, `cp`, …) and fail on Windows. For Linux packaging from a Windows machine, use WSL2 with the build dependencies installed inside it.

### Windows

| Format | Command | Output | Status |
|--------|---------|--------|--------|
| Portable zip | `wails3 task package:portable` | `dist/NowQsVRMCompanion-portable.zip` (exe + icon + README.txt) | ✅ verified |
| NSIS installer | `wails3 task windows:package` | `bin/NowQsVRMCompanion-amd64-installer.exe` | unverified |
| MSIX | `wails3 task windows:package FORMAT=msix` | `bin/NowQsVRMCompanion-amd64.msix` | unverified |

- NSIS needs `makensis` on PATH (e.g. `winget install NSIS.NSIS`); the WebView2 bootstrapper is generated automatically. Per-user install: add `INSTALL_SCOPE=user`.
- MSIX needs the packaging tools once: `wails3 task install:msix:tools`.

### Linux

```bash
wails3 task linux:package           # AppImage + .deb + .rpm + Arch package
# or individually:
wails3 task linux:create:appimage
wails3 task linux:create:deb
wails3 task linux:create:rpm
wails3 task linux:create:aur
```

Outputs land in `bin/`; deb/rpm metadata lives in `build/linux/nfpm/nfpm.yaml`. Requires the native build dependencies listed above. Build verified in WSL2 (deb/rpm/Arch/AppImage all produced); the Linux `.deb` has been installed and run on a real desktop session (Ubuntu Wayland), while the rpm/Arch packages and AppImage have not been runtime-verified (AppImage is extract-checked only).

For a GTK3 binary, build the frontend (`cd frontend && npm ci && npm run build`) and run `./scripts/build-linux-gtk3.sh`; the default `nfpm.yaml` dependencies target GTK4/WebKitGTK 6.0, so a GTK3 `.deb` must declare `libgtk-3-0` + `libwebkit2gtk-4.0-37` (Debian 10) or `libwebkit2gtk-4.1-0` instead.

### macOS

```bash
wails3 task darwin:package             # bin/NowQsVRMCompanion.app (ad-hoc signed)
wails3 task darwin:package:dmg         # styled .dmg (assets in build/darwin/)
wails3 task darwin:package:universal   # universal .app (arm64 + amd64)
```

For distribution, sign with a Developer ID via `wails3 task darwin:sign` / `darwin:sign:notarize` (configure with `wails3 setup`). Not yet release-verified.

## 🖥️ Platform support

| Capability | Windows | Linux | macOS |
|------------|---------|-------|-------|
| VRM avatar, chat, LLM, plugins, skills, i18n | ✅ | ✅ | ✅ |
| System TTS | SAPI | `espeak-ng` (install) | `say` (built in) |
| Local speech recognition | SAPI | — (use cloud Whisper) | — (use cloud Whisper) |
| Clipboard read | ✅ | `wl-clipboard`/`xclip`/`xsel` (install) | `pbpaste` (built in) |
| Gaze follow / idle nap | ✅ | degraded (off) | degraded (off) |
| Screen capture / recording / OCR plugin (`nowqs.screen`) | ✅ | ✅ core chain (capture/annotation/OCR/translate/recording; camera/cursor & keystroke overlays/scroll capture pending) | — (`platforms` gated) |
| API key storage | DPAPI | AES-GCM key file | AES-GCM key file |
| Autostart | HKCU Run | XDG `.desktop` | LaunchAgent |

A CI workflow (`.github/workflows/build.yml`) with a three-platform build+test matrix is ready but not enabled yet (Actions is off on the remote). Linux/macOS support is new (v0.106+); issues and reports are welcome.

## 🧩 Plugins & skills

Plugins are independent executables (Go / Rust / Node / Python / …) supervised by the host: crash-isolated, permission-gated, idle-reaped (or `keepAlive`), with a 16 MB single-line JSON-RPC protocol. Start from [`plugin-template`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/plugin-template) in the [NowQsVRMCompanionPlugin](http://git.nowqs.top/NowQs/vrm-companion-plugin.git) repository or read the full guide in [PLUGINS.md](PLUGINS.md).

| Example | What it shows |
|---------|---------------|
| [`demo.echo`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/demo.echo) | Commands, toolbar, config, events, tools, UI panel |
| [`nowqs.notes`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/nowqs.notes) | Notes / todos / reminders with a full panel UI |
| [`nowqs.screen`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/nowqs.screen) | Capture / pin / OCR / translate / record + editor |
| [`plugin-template`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/plugin-template) | Bilingual manifest + i18n scaffolding |
| [`examples/skill-template`](examples/skill-template/) | Skill authoring starting point |

## 🗂️ Project structure

```
NowQsVRMCompanion/
├── main.go                 # composition root: config, services, windows, tray, lifecycle
├── embeds.go               # all go:embed declarations, injected into domain packages
├── internal/
│   ├── platform/           # OS glue: processes, autostart, transparency, gaze/idle, logging
│   ├── plugin/             # plugin discovery, lifecycle, RPC, manifests, zip install
│   ├── window/             # windows, panels, plugin pages, window behavior
│   ├── shortcut/           # global shortcuts (+ Wayland portal retry)
│   ├── agent/              # LLM service facade exposed to the frontend
│   ├── config/ session/ skill/ voice/ search/ websearch/ clipboard/
│   └── zipx/               # shared zip read/extract with safety limits
├── i18n/ llm/ secrets/ settings/   # shared infrastructure packages
├── frontend/               # Vue 3 + TypeScript UI and generated bindings
├── examples/               # skill authoring template (plugin examples live in NowQsVRMCompanionPlugin)
└── builtin-skills/         # bundled skills
```

Domain packages depend one way (`agent → plugin → {window, shortcut}`); cross-domain
hooks are injected by `main.go` as package-level wiring, never as exported binding
methods. Services live in their domain package, so generated bindings mirror
`internal/<domain>/`.

## 🔧 Tech stack

- [Wails v3](https://v3.wails.io) (beta.34) + Go backend
- Vue 3 + TypeScript + vue-i18n frontend
- Three.js + [`@pixiv/three-vrm`](https://github.com/pixiv/three-vrm) rendering + `three-vrm-animation` (VRMA)
- Shared Go `i18n` package for host/tray/plugin-host messages
- Out-of-process Node (or any) sidecars for plugins

## 📚 Documentation

- [PLUGINS.md](PLUGINS.md) — plugin manifest schema, RPC protocol, lifecycle, permissions
- [SKILLS.md](SKILLS.md) — skill format and built-in skills
- [frontend/README.md](frontend/README.md) — frontend structure, window routing, theming/i18n
- `DEVELOPMENT.md` — main design doc & implementation log (lives in the parent workspace, outside this repository)

## 🗺️ Current limitations

- Lip-sync estimates vowels from audio formants (no text/phoneme alignment); VRMA clips are user-supplied — there is no motion recorder/editor; the system prompt lists at most 8 custom motions (others can still be triggered by an exact `[motion:name]` tag).
- The Windows portable build and Linux `.deb` are runtime-verified on real machines; rpm/Arch packages and AppImage are build/extract-checked in WSL2 only (AppImage is extract-checked, not GUI-smoke-tested); NSIS/MSIX and macOS packages are scaffolded but unverified (see [Packaging](#-packaging)).
- The cloud channel needs your own OpenAI-compatible endpoint and API key.
- On Linux/macOS: gaze follow and idle nap are disabled; `nowqs.screen` is partially ported on Linux (camera, cursor/keystroke overlays and scroll capture pending) and unsupported on macOS; global hotkeys may require accessibility permissions on macOS.
- Mobile build scaffolding exists but is not a supported target.
