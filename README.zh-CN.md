<p align="center">
  <img src="frontend/public/nowqs-logo.svg" width="96" alt="NowQs 图标" />
</p>

<h1 align="center">NowQsVRMCompanion</h1>

<p align="center">
  支持 VRM 模型的桌面伴侣 Agent——Windows / Linux / macOS：<br/>
  桌面宠物 + 本地/云端 LLM + 语音 + 插件/技能生态
</p>

<p align="center">
  <a href="README.md">English</a> | 简体中文
</p>

<p align="center">
  <img src="https://img.shields.io/badge/版本-v0.107-blue?style=flat-square" alt="版本" />
  <img src="https://img.shields.io/badge/平台-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey?style=flat-square" alt="平台" />
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Vue-3-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white" alt="Vue" />
  <img src="https://img.shields.io/badge/Wails-v3%20beta.34-red?style=flat-square" alt="Wails" />
</p>

---

NowQsVRMCompanion 把一个有生命的 3D 角色放上你的桌面：她会待机呼吸、眨眼、打盹，视线跟随鼠标，通过本地或云端 LLM 与你对话——带语音、带情绪，还有可扩展的插件/技能生态。窗口透明、置顶，透明区域的鼠标操作会自动穿透到下层窗口，只有模型可见部分和可见控件响应交互，不打扰你的正常工作。

## ✨ 功能特性

- **3D VRM 形象**——透明无边框置顶窗口，支持拖拽摆放；透明区域自动鼠标穿透（仅模型可见像素与工具栏/气泡/提示等可见控件响应鼠标），并保留整窗点击穿透开关（`Ctrl+Alt+T`）；待机时会呼吸、眨眼、打盹，视线跟随鼠标；模型输出的情绪标签驱动表情，说话时按音频共振峰估算元音口型；还可选用 `.vrma` 动作片段替换内置的 nod/shake/wave/cheer；任意 `.vrm` 模型放入 `models` 目录即可使用。
- **双通道 LLM**——[Ollama](https://ollama.com)（本地）与任意 OpenAI 兼容端点（云端），运行时可切换并支持自动回退；**「仅本地」隐私锁**把全部流量锁定在本地通道；支持流式回复、联网搜索增强与工具调用（插件命令可作为 LLM 工具暴露给模型）。
- **对话**——多会话历史、Markdown 渲染、图片附件、人设、命令面板（`Ctrl+Shift+Space`）与 `/` 斜杠命令。
- **语音**——TTS：系统语音（Windows SAPI / macOS `say` / Linux `espeak-ng`）、OpenAI 兼容或 VOICEVOX；ASR：Windows SAPI 或云端 Whisper（全平台）；支持全局语音输入热键。
- **中英双语界面**——前端、Go 宿主、托盘、插件宿主消息与插件清单全部支持中/英实时切换（默认跟随系统）；提供浅色/深色主题。
- **插件生态**——进程外 sidecar，可用任意语言编写，通过 stdio 上的 NDJSON JSON-RPC 通信；支持命令、工具栏按钮、配置 schema（secret 加密落盘）、事件钩子、插件专属全局快捷键、LLM 工具与沙箱 UI 面板；清单支持双语与可选 `platforms` 平台门禁。插件管理提供「插件市场 + 已安装」双页签，支持官方/自定义市场源、按源缓存与离线回退、一键安装/更新/卸载（卸载保留配置与插件数据）、zip 安装与 zip-slip 防护。详见插件仓库的 [PLUGINS.zh-CN.md](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.zh-CN.md)（简体中文）或 [PLUGINS.md](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.md)（English）。
- **技能**——纯文本 `SKILL.md` 剧本按需注入提示词；内置 `find-skills`、`image-prompt`、`web-search`、`notes-todo`。详见 [SKILLS.md](SKILLS.md)。
- **插件仓库**——示例插件位于配套仓库 [NowQsVRMCompanionPlugin](http://git.nowqs.top/NowQs/vrm-companion-plugin.git)：`nowqs.screen`（截屏/贴图/离线识字/屏幕翻译/录屏 + 编辑器；Windows 全功能，Linux 已移植截屏/标注/OCR/翻译/录屏核心链路，摄像头/光标击键提示/滚动截屏待移植，macOS 不支持）、`nowqs.notes`（Markdown 便签）、`nowqs.todos`（待办清单）、`nowqs.reminders`（定时提醒）、`demo.echo`（最小回声演示）与 `plugin-template`。主程序不再内置或自动安装，可在 **插件管理 → 插件市场** 一键安装（官方索引由插件仓库 `market/index.json` 提供），或在 **已安装** 页用 zip 安装/手动复制到用户插件目录；示例均为 Node.js sidecar，需先安装 Node.js（deb 包已通过 `recommends` 声明，apt 默认随装）。
- **多窗口与热键**——对话、设置、命令面板、翻译窗口、剪贴板翻译、插件面板与管理窗口均支持全局热键直达。
- **隐私设计**——API Key 加密落盘（Windows DPAPI；Linux/macOS 用 AES-256-GCM + 每用户 `0600` 密钥文件）；插件权限显式声明；录屏时的击键提示浮层只读显示，绝不写盘。

## 🚀 快速开始（从源码构建）

前置条件（全平台）：[Go](https://go.dev) 1.26+、[Node.js](https://nodejs.org) 18+（npm）、[Wails v3 CLI](https://v3.wails.io)（beta.34）。打包任务通过 `wails3 task …` 运行（已安装独立 [go-task](https://taskfile.dev) 时也可直接使用 `task`）。

各平台额外依赖：

- **Windows 10/11 x64**——WebView2 运行时（多数系统已预装）。
- **Linux x64**——GTK4 + WebKitGTK 6.0 开发包（Debian/Ubuntu：`sudo apt install libgtk-4-dev libwebkitgtk-6.0-dev`）及 C 编译器（gcc/clang）。可选依赖：`espeak-ng`（系统语音）、`wl-clipboard` / `xclip` / `xsel`（剪贴板读取）；`nowqs.screen` 插件另需 `ffmpeg`、`tesseract-ocr`（OCR）、`zenity`（另存对话框）等，按需安装。
  - **旧版 GTK3 + WebKit2GTK 4.0 系统**（如 Debian 10 buster armhf）：
    - 安装 `libgtk-3-dev libwebkit2gtk-4.0-dev libsoup2.4-dev`，使用 `./scripts/build-linux-gtk3.sh` 构建（`-tags production,gtk3`）。
    - 脚本会生成临时 pkg-config 别名（`webkit2gtk-4.1` → `4.0`、`libsoup-3.0` → `2.4`），并仅修补本机 Wails beta.34 模块缓存，以适配 WebKitGTK 2.38 API 与 32 位 ABI 差异（含从 `x-wails-body-b64` 请求头解码 RPC 请求体，配合 `frontend/src/wailsTransport.ts`，因为 WebKitGTK < 2.40 无法读取自定义协议 POST 体）；`go.mod` / `go.sum` 不变。
    - 前端固定 `three@0.137.0`（最后一个保留 WebGL1 骨骼矩阵 uniform 回退的版本），因此 3D 模型既能在仅支持 WebGL1 且无 `OES_texture_float` 的 WebKitGTK 2.38 上渲染，也兼容现代 WebGL2 WebView。
    - X11 下窗口透明背景需要运行合成器（如 LXDE/Openbox 上安装 `xcompmgr`，并在 `~/.config/lxsession/LXDE/autostart` 中添加 `@xcompmgr -n`）；没有合成器时，X 服务器会保持窗口不透明。
- **macOS 12+**——Xcode 命令行工具（`xcode-select --install`）。系统语音（`say`）与剪贴板（`pbpaste`）内置。

```bash
# 安装前端依赖
cd frontend && npm install && cd ..

# 开发模式（热重载）
wails3 dev

# 生产构建 → bin/NowQsVRMCompanion(.exe)
wails3 build

# 可选：便携版 zip → dist/NowQsVRMCompanion-portable.zip
wails3 task package:portable
```

修改 Go 导出方法后，需要重新生成前端绑定：

```bash
wails3 generate bindings -clean=true -ts -i
```

## 📖 运行

运行 `bin/NowQsVRMCompanion.exe`（Windows）或 `bin/NowQsVRMCompanion`（Linux/macOS）。首次启动会自动创建数据目录：

```text
%APPDATA%\NowQsVRMCompanion\
├── config.json     # 设置（API Key 加密落盘）
├── sessions.json   # 多会话对话历史
├── models\         # .vrm 模型
├── motions\        # .vrma 动作片段（nod/shake/wave/cheer 同名会替换内置动作）
├── plugins\        # 插件（开发指南见插件仓库 PLUGINS.md）
└── skills\         # 技能（见 SKILLS.md）
```

Linux 下目录为 `~/.config/NowQsVRMCompanion/`；macOS 下为 `~/Library/Application Support/NowQsVRMCompanion/`。

可选：把 `.vrma` 动作片段放入 `motions/` 目录（可在 **设置 → 形象 → 动作目录** 直接打开）。命名为 `nod.vrma`、`shake.vrma`、`wave.vrma` 或 `cheer.vrma` 会替换同名内置动作；其余文件名会作为 `[motion:名称]` 提供给模型（系统提示词最多列出前 8 个自定义动作；名称须 ≤48 个字符且不含方括号），并可在设置列表中点击试播。

默认全局热键（可在 **设置 → 快捷键** 中修改）：

| 热键 | 功能 |
|------|------|
| `Ctrl+Shift+Space` | 命令面板 |
| `Ctrl+Alt+C` | 对话窗口 |
| `Ctrl+Alt+H` | 显示/隐藏形象 |
| `Ctrl+Alt+S` | 设置 |
| `Ctrl+Alt+F` | 翻译窗口 |
| `Ctrl+Alt+X` | 剪贴板翻译 |
| `Ctrl+Alt+T` | 整窗鼠标穿透开关 |
| `Ctrl+Alt+V` | 语音输入 |

语言（`跟随系统 / 中文 / English`）与主题（`浅色 / 深色`）可在 **设置 → 通用** 中切换，切换后立即作用于全部窗口、托盘与插件宿主消息，无需重启。

**鼠标交互**：主窗透明区域不会拦截鼠标，点击与滚轮会落到下层窗口；模型可见区域可点击回应并拖拽移动窗口，工具栏按钮、气泡、提示等可见控件仍可正常操作。需要整窗都不接收鼠标时，用 `Ctrl+Alt+T` 或托盘菜单开启「点击穿透」。透明区域的悬停同样不会传给主窗，但视线跟随仍读取全局光标位置。

## 📦 打包

先执行 `wails3 build`，再通过 `wails3 task …` 运行打包任务（已安装 go-task 时也可直接使用 `task …`）。`wails3 task package` 会自动分发到当前平台的打包任务。

> **注意：各平台打包任务须在对应平台上运行。**Linux/macOS 任务使用 Unix shell 命令（`mkdir -p`、`cp` 等），在 Windows 上会失败。在 Windows 机器上打 Linux 包请使用 WSL2（构建依赖需装在 WSL 内部）。

### Windows

| 格式 | 命令 | 产物 | 状态 |
|------|------|------|------|
| 便携版 zip | `wails3 task package:portable` | `dist/NowQsVRMCompanion-portable.zip`（exe + 图标 + README.txt） | ✅ 已验证 |
| NSIS 安装包 | `wails3 task windows:package` | `bin/NowQsVRMCompanion-amd64-installer.exe` | 🚧 未验证 |
| MSIX | `wails3 task windows:package FORMAT=msix` | `bin/NowQsVRMCompanion-amd64.msix` | 🚧 未验证 |

- NSIS 需要 `makensis` 在 PATH 中（`winget install NSIS.NSIS`）；WebView2 引导安装器会自动生成；按用户安装时传入 `INSTALL_SCOPE=user`。
- MSIX 需一次性安装打包工具：`wails3 task install:msix:tools`。

### Linux

```bash
wails3 task linux:package           # AppImage + .deb + .rpm + Arch 包
# 或单独执行：
wails3 task linux:create:appimage
wails3 task linux:create:deb
wails3 task linux:create:rpm
wails3 task linux:create:aur
```

产物输出到 `bin/`；deb/rpm 元数据位于 `build/linux/nfpm/nfpm.yaml`。构建前需安装上文列出的原生依赖。已在 WSL2 中验证构建（deb/rpm/Arch/AppImage 四种均有产出）；Linux `.deb` 已在实机桌面（Ubuntu Wayland）安装并运行验证，GTK3 `.deb` 已在 Debian 10 armhf（TinkerBoard）实机构建、安装并验证；rpm/Arch 包与 AppImage 尚未做实机运行验证（AppImage 仅做解包与内嵌二进制校验）。

GTK3 二进制：先构建前端（`cd frontend && npm ci && npm run build`），再运行 `./scripts/build-linux-gtk3.sh`；默认 `nfpm.yaml` 的依赖面向 GTK4/WebKitGTK 6.0，GTK3 `.deb` 需改为声明 `libgtk-3-0` + `libwebkit2gtk-4.0-37`（Debian 10）或 `libwebkit2gtk-4.1-0`。

### macOS

```bash
wails3 task darwin:package             # bin/NowQsVRMCompanion.app（adhoc 签名）
wails3 task darwin:package:dmg         # 带样式的 .dmg（素材在 build/darwin/）
wails3 task darwin:package:universal   # universal .app（arm64 + amd64）
```

正式分发需使用 Developer ID 签名：`wails3 task darwin:sign` / `darwin:sign:notarize`（通过 `wails3 setup` 配置）。尚未进行发布验证。

## 🖥️ 平台支持

| 能力 | Windows | Linux | macOS |
|------|---------|-------|-------|
| VRM 形象、对话、LLM、插件、技能、多语言 | ✅ | ✅ | ✅ |
| 系统语音 | SAPI | `espeak-ng`（需安装） | `say`（内置） |
| 本地语音识别 | SAPI | —（需使用云端 Whisper） | —（需使用云端 Whisper） |
| 剪贴板读取 | ✅ | `wl-clipboard`/`xclip`/`xsel`（需安装） | `pbpaste`（内置） |
| 视线跟随 / 空闲打盹 | ✅ | ✅ X11（cgo 构建；Wayland/无 cgo 降级） | 降级关闭 |
| 截屏/录屏/识字插件（`nowqs.screen`） | ✅ | ✅ 核心链路（截屏/标注/OCR/翻译/录屏；摄像头/光标击键提示/滚动截屏待移植） | —（`platforms` 门禁） |
| API Key 存储 | DPAPI | AES-GCM 密钥文件 | AES-GCM 密钥文件 |
| 开机自启 | 注册表 Run | XDG `.desktop` | LaunchAgent |

CI 工作流（`.github/workflows/build.yml`）已备好三平台构建 + 测试矩阵，当前未启用（远端仓库未开启 Actions）。Linux/macOS 支持为新增（v0.106+），欢迎反馈问题。

## 🧩 插件与技能

插件是宿主监管下的独立可执行程序（Go / Rust / Node / Python / …）：崩溃隔离、权限门禁、空闲回收（或 `keepAlive` 常驻），单行 JSON-RPC 消息上限 16 MB。从 [NowQsVRMCompanionPlugin](http://git.nowqs.top/NowQs/vrm-companion-plugin.git) 仓库的 [`plugin-template`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/plugin-template) 起步，或阅读插件仓库的 [PLUGINS.zh-CN.md](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.zh-CN.md) 完整指南（简体中文；[English](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.md)）。

主程序的 **插件管理** 窗口提供「插件市场 + 已安装」双页签：插件市场默认读取插件仓库的 `market/index.json` 官方索引，也支持添加自定义市场源，按源缓存并在离线时回退；已安装页可检查更新、更新、卸载（保留配置与 `plugin-data`）以及 zip 安装。

| 示例 | 展示内容 |
|------|----------|
| [`demo.echo`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/demo.echo) | 命令、工具栏、配置、事件、工具、UI 面板 |
| [`nowqs.notes`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/nowqs.notes) | Markdown 便签 + 完整面板 UI（编辑/预览/独立窗口） |
| [`nowqs.todos`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/nowqs.todos) | 待办清单（截止日期/优先级/完成状态）+ 面板 UI |
| [`nowqs.reminders`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/nowqs.reminders) | 定时提醒（到点气泡/对话通知、可选朗读）+ 面板 UI |
| [`nowqs.screen`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/nowqs.screen) | 截屏/贴图/识字/翻译/录屏 + 编辑器 |
| [`plugin-template`](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/plugin-template) | 双语清单 + i18n 脚手架 |
| [`examples/skill-template`](examples/skill-template/) | 技能编写起点 |

## 🗂️ 项目结构

```text
NowQsVRMCompanion/
├── main.go                 # 组合根：配置、服务、窗口、托盘、生命周期装配
├── embeds.go               # 全部 go:embed 声明，按构造参数注入各域包
├── internal/
│   ├── platform/           # 平台胶水：进程、自启、透明、透明区域点击穿透、视线/闲置、日志
│   ├── plugin/             # 插件发现、生命周期、RPC、清单、zip 安装
│   ├── window/             # 窗口、面板、插件子页面、窗口行为
│   ├── shortcut/           # 全局快捷键（含 Wayland portal 重试）
│   ├── agent/              # 暴露给前端的 LLM 服务门面
│   ├── config/ session/ skill/ voice/ search/ websearch/ clipboard/
│   └── zipx/               # 插件/技能共用 zip 读取解压（安全上限）
├── i18n/ llm/ secrets/ settings/   # 共享基础设施包
├── frontend/               # Vue 3 + TypeScript UI 与生成的 bindings
├── examples/               # 技能编写模板（插件示例位于独立仓库 NowQsVRMCompanionPlugin）
└── builtin-skills/         # 内置技能
```

域包依赖保持单向（`agent → plugin → {window, shortcut}`）；跨域钩子由 `main.go` 以包级函数注入，不会成为导出绑定方法。服务定义在所属域包中，生成的 bindings 因此镜像 `internal/<域>/` 路径。

## 🔧 技术栈

- [Wails v3](https://v3.wails.io)（beta.34）+ Go 后端
- Vue 3 + TypeScript + vue-i18n 前端
- Three.js + [`@pixiv/three-vrm`](https://github.com/pixiv/three-vrm) 渲染 + `three-vrm-animation`（VRMA）
- 宿主/托盘/插件宿主消息共享 Go `i18n` 包
- 插件为进程外 Node（或任意语言）sidecar

## 📚 文档

- [PLUGINS.zh-CN.md](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.zh-CN.md)（[English](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.md)）——插件清单 schema、RPC 协议、生命周期、权限（维护于插件仓库 `NowQsVRMCompanionPlugin`）
- [NowQsVRMCompanionPlugin README](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/README.zh-CN.md)（[English](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/README.md)）——官方插件列表、安装、市场索引、UI 主题与多语言
- [SKILLS.md](SKILLS.md)——技能格式与内置技能
- [frontend/README.md](frontend/README.md)——前端结构、窗口路由、主题/多语言
- `DEVELOPMENT.md`——主设计文档与实现记录（位于上级工作区目录，不在本仓库内）

## 🗺️ 当前限制

- 口型由音频共振峰估算元音（非文本/音素对齐）；VRMA 片段需用户自备，暂无动作录制/编辑器；系统提示词最多列出前 8 个自定义动作（其余仍可被精确的 `[motion:名称]` 标签触发）。
- Windows 便携版与 Linux `.deb` 已在实机运行验证；rpm/Arch 包与 AppImage 仅在 WSL2 构建/校验（AppImage 仅完成解包校验，尚未进行 GUI 冒烟测试）；NSIS/MSIX 与 macOS 打包脚手架已就绪但未验证（详见[打包](#-打包)）。
- 云端通道需自备 OpenAI 兼容端点与 API Key。
- 在 Linux 上：视线跟随与空闲打盹在 X11 + cgo 构建下可用（已在 Debian 10 armhf GTK3 实机验证），纯 Wayland 或无 cgo 构建会降级或关闭；macOS 上关闭。`nowqs.screen` 在 Linux 为部分移植（摄像头/光标击键提示/滚动截屏待移植），macOS 不适用；macOS 全局热键可能需要在系统设置中授予辅助功能权限。
- 移动端构建脚手架存在但非支持目标。
