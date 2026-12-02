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

- **3D VRM avatar** — transparent frameless always-on-top window; drag to place, toggle click-through; idle breathing/blinking/nap; gaze follows the mouse; emotion tags in model output drive facial expressions; lip-sync while speaking. Drop any `.vrm` model into the models folder.
- **Dual-channel LLM** — [Ollama](https://ollama.com) (local) and any OpenAI-compatible endpoint (cloud), switchable at runtime with fallback; a **"local only" privacy lock** pins all traffic to the local channel; streaming replies; web-search augmentation; tool calling (plugin commands are exposed as LLM tools).
- **Chat** — multi-session history, Markdown rendering, image attachments, personas, command palette (`Ctrl+Shift+Space`) and `/slash` commands.
- **Voice** — TTS via the system voice (Windows SAPI / macOS `say` / Linux `espeak-ng`), OpenAI-compatible or VOICEVOX; ASR via Windows SAPI or cloud Whisper (all platforms); global voice-input hotkey.
- **Bilingual UI (中文 / English)** — front end, Go host, tray, plugin host messages and plugin manifests all live-switch between Chinese and English (follows the system by default); light/dark themes.
- **Plugin ecosystem** — out-of-process sidecars in *any* language speaking NDJSON JSON-RPC over stdio: commands, toolbar buttons, config schemas (secrets encrypted at rest), event hooks, per-plugin global shortcuts, LLM tools, and sandboxed UI panels; bilingual manifests; optional `platforms` gating; zip install with zip-slip protection. See [PLUGINS.md](PLUGINS.md).
- **Skills** — plain-text `SKILL.md` playbooks injected into the prompt on demand; built-ins: `find-skills`, `image-prompt`, `web-search`, `notes-todo`. See [SKILLS.md](SKILLS.md).
- **Bundled example plugins** — screen capture / pinning / offline OCR / screen translation / screen recording with editor (`nowqs.screen`, Windows only), Markdown notes / todos / timed reminders (`nowqs.notes`), and a minimal echo demo (`demo.echo`).
- **Multi-window & hotkeys** — chat, settings, command palette, translate window, clipboard translate, plugin panels and managers, all reachable via global hotkeys.
- **Privacy by design** — API keys encrypted at rest (Windows DPAPI; AES-256-GCM with a per-user `0600` key file on Linux/macOS); per-plugin permission declarations; recording keystroke overlays are read-only and never written to disk.

## 🚀 Quick start (build from source)

Prerequisites (all platforms): [Go](https://go.dev) 1.26+, [Node.js](https://nodejs.org) 18+ (npm), the [Wails v3 CLI](https://v3.wails.io) (beta.34). [go-task](https://taskfile.dev) is only needed for Windows portable packaging.

Per-platform extras:

- **Windows 10/11 x64** — WebView2 runtime (preinstalled on most systems).
- **Linux x64** — GTK4 + WebKitGTK 6.0 dev packages (`sudo apt install libgtk-4-dev libwebkitgtk-6.0-dev` on Debian/Ubuntu); a C compiler (gcc/clang). Optional: `espeak-ng` (system TTS), `wl-clipboard` / `xclip` / `xsel` (clipboard read).
- **macOS 12+** — Xcode Command Line Tools (`xcode-select --install`). System TTS (`say`) and clipboard (`pbpaste`) are built in.

```bash
# frontend dependencies
cd frontend && npm install && cd ..

# development mode (hot reload)
wails3 dev

# production build → bin/NowQsVRMCompanion(.exe)
wails3 build

# optional: portable zip → dist/NowQsVRMCompanion-portable.zip
task package:portable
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
├── plugins\        # plugins (see PLUGINS.md)
└── skills\         # skills (see SKILLS.md)
```

On Linux the directory is `~/.config/NowQsVRMCompanion/`; on macOS `~/Library/Application Support/NowQsVRMCompanion/`.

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

## 🖥️ Platform support

| Capability | Windows | Linux | macOS |
|------------|---------|-------|-------|
| VRM avatar, chat, LLM, plugins, skills, i18n | ✅ | ✅ | ✅ |
| System TTS | SAPI | `espeak-ng` (install) | `say` (built in) |
| Local speech recognition | SAPI | — (use cloud Whisper) | — (use cloud Whisper) |
| Clipboard read | ✅ | `wl-clipboard`/`xclip`/`xsel` (install) | `pbpaste` (built in) |
| Gaze follow / idle nap | ✅ | degraded (off) | degraded (off) |
| Screen capture / recording / OCR plugin (`nowqs.screen`) | ✅ | — (`platforms` gated) | — (`platforms` gated) |
| API key storage | DPAPI | AES-GCM key file | AES-GCM key file |
| Autostart | HKCU Run | XDG `.desktop` | LaunchAgent |

A CI workflow (`.github/workflows/build.yml`) builds and tests all three platforms on every push. Linux/macOS support is new (v0.106+); issues and reports are welcome.

## 🧩 Plugins & skills

Plugins are independent executables (Go / Rust / Node / Python / …) supervised by the host: crash-isolated, permission-gated, idle-reaped (or `keepAlive`), with a 16 MB single-line JSON-RPC protocol. Start from [`examples/plugin-template/`](examples/plugin-template/) or read the full guide in [PLUGINS.md](PLUGINS.md).

| Example | What it shows |
|---------|---------------|
| [`examples/demo.echo`](examples/demo.echo/) | Commands, toolbar, config, events, tools, UI panel |
| [`examples/nowqs.notes`](examples/nowqs.notes/) | Notes / todos / reminders with a full panel UI |
| [`examples/nowqs.screen`](examples/nowqs.screen/) | Capture / pin / OCR / translate / record + editor |
| [`examples/plugin-template`](examples/plugin-template/) | Bilingual manifest + i18n scaffolding |
| [`examples/skill-template`](examples/skill-template/) | Skill authoring starting point |

## 🔧 Tech stack

- [Wails v3](https://v3.wails.io) (beta.34) + Go backend
- Vue 3 + TypeScript + vue-i18n frontend
- Three.js + [`@pixiv/three-vrm`](https://github.com/pixiv/three-vrm) rendering
- Shared Go `i18n` package for host/tray/plugin-host messages
- Out-of-process Node (or any) sidecars for plugins

## 📚 Documentation

- [PLUGINS.md](PLUGINS.md) — plugin manifest schema, RPC protocol, lifecycle, permissions
- [SKILLS.md](SKILLS.md) — skill format and built-in skills
- [frontend/README.md](frontend/README.md) — frontend structure, window routing, theming/i18n
- `DEVELOPMENT.md` — main design doc & implementation log (lives in the parent workspace, outside this repository)

## 🗺️ Current limitations

- VRMA animation clips are not wired yet (expression/motion tags drive basic expressions); phoneme-level lip-sync is pending.
- The NSIS installer path is unverified; use the portable zip or run the built exe. Linux/macOS packaging (AppImage/deb/`.app`) is scaffolded by Wails but not yet release-verified.
- The cloud channel needs your own OpenAI-compatible endpoint and API key.
- On Linux/macOS: gaze follow and idle nap are disabled; the `nowqs.screen` plugin is Windows-only; global hotkeys may require accessibility permissions on macOS.
- Mobile build scaffolding exists but is not a supported target.

## 📝 Note on the name

Formerly `vrm-companion` / `VRM Companion`; renamed to **NowQsVRMCompanion** in v0.49. On first launch the old data directory `%APPDATA%\vrm-companion` is migrated automatically (config, sessions, plugins, skills and models are preserved).
