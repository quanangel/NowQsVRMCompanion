<p align="center">
  <img src="frontend/public/nowqs-logo.svg" width="96" alt="NowQs 图标" />
</p>

<h1 align="center">NowQsVRMCompanion</h1>

<p align="center">
  支持 VRM 模型的 Windows 桌面伴侣 Agent——<br/>
  桌面宠物 + 本地/云端 LLM + 语音 + 插件/技能生态。
</p>

<p align="center">
  <a href="README.md">English</a> | 简体中文
</p>

<p align="center">
  <img src="https://img.shields.io/badge/版本-v0.105-blue" alt="版本" />
  <img src="https://img.shields.io/badge/平台-Windows%2010%2F11%20x64-lightgrey" alt="平台" />
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Vue-3-4FC08D?logo=vuedotjs&logoColor=white" alt="Vue" />
  <img src="https://img.shields.io/badge/Wails-v3%20beta.34-red" alt="Wails" />
</p>

---

NowQsVRMCompanion 把一个有生命的 3D 角色放上你的桌面：她会待机呼吸、眨眼、打盹，视线跟随鼠标，通过本地或云端 LLM 与你对话——带语音、带情绪，还有可扩展的插件/技能生态。一切都运行在一个透明、置顶、可点击穿透的窗口里，不打扰你的正常工作。

## ✨ 功能特性

- **3D VRM 形象**——透明无边框置顶窗口；拖拽摆放、点击穿透开关；待机呼吸/眨眼/打盹；视线跟随鼠标；模型输出的情绪标签驱动表情；说话时口型同步。任意 `.vrm` 模型放入 models 目录即可使用。
- **双通道 LLM**——[Ollama](https://ollama.com)（本地）与任意 OpenAI 兼容端点（云端），运行时可切换并支持回退；**「仅本地」隐私锁**把全部流量锁定在本地通道；流式回复；联网搜索增强；工具调用（插件命令可作为 LLM 工具暴露给模型）。
- **对话**——多会话历史、Markdown 渲染、图片附件、人设、命令面板（`Ctrl+Shift+Space`）与 `/斜杠` 命令。
- **语音**——TTS：SAPI / OpenAI / VOICEVOX；ASR：SAPI / Whisper；全局语音输入热键。
- **中英双语界面**——前端、Go 宿主、托盘、插件宿主消息与插件清单全部中/英活刷新（默认跟随系统）；浅色/深色主题。
- **插件生态**——进程外 sidecar，*任意语言* 编写，stdio 上 NDJSON JSON-RPC：命令、工具栏按钮、配置 schema（secret 走 DPAPI）、事件钩子、插件专属全局快捷键、LLM 工具、沙箱 UI 面板；清单双语；zip 安装带 zip-slip 防护。见 [PLUGINS.md](PLUGINS.md)。
- **技能**——纯文本 `SKILL.md` 剧本按需注入提示词；内置 `find-skills`、`image-prompt`、`web-search`、`notes-todo`。见 [SKILLS.md](SKILLS.md)。
- **内置示例插件**——截屏/贴图/离线识字/屏幕翻译/录屏+编辑器（`nowqs.screen`）、Markdown 便签/待办/定时提醒（`nowqs.notes`）、最小回声演示（`demo.echo`）。
- **多窗口与热键**——对话、设置、命令面板、翻译窗、剪贴板翻译、插件面板与管理窗，全部有全局热键直达。
- **隐私设计**——API Key 用 Windows DPAPI 加密；插件权限显式声明；录屏击键浮显覆盖层只读、绝不写盘。

## 🚀 快速开始（从源码构建）

前置条件：Windows 10/11 x64、[Go](https://go.dev) 1.26+、[Node.js](https://nodejs.org) 18+（npm）、[Wails v3 CLI](https://v3.wails.io)（beta.34）、WebView2 运行时（多数系统已预装）。[go-task](https://taskfile.dev) 仅便携版打包需要。

```bash
# 前端依赖
cd frontend && npm install && cd ..

# 开发模式（热重载）
wails3 dev

# 生产构建 → bin/NowQsVRMCompanion.exe
wails3 build

# 可选：便携版 zip → dist/NowQsVRMCompanion-portable.zip
task package:portable
```

修改 Go 导出方法后需要重新生成前端绑定：

```bash
wails3 generate bindings -clean=true -ts -i
```

## 📖 运行

双击 `bin/NowQsVRMCompanion.exe`。首次启动自动创建数据目录：

```
%APPDATA%\NowQsVRMCompanion\
├── config.json     # 设置（API Key 为 DPAPI 加密）
├── sessions.json   # 多会话对话历史
├── models\         # .vrm 模型
├── plugins\        # 插件（见 PLUGINS.md）
└── skills\         # 技能（见 SKILLS.md）
```

默认全局热键（设置 → 快捷键 可改）：

| 热键 | 功能 |
|------|------|
| `Ctrl+Shift+Space` | 命令面板 |
| `Ctrl+Alt+C` | 对话窗口 |
| `Ctrl+Alt+H` | 显示/隐藏形象 |
| `Ctrl+Alt+S` | 设置 |
| `Ctrl+Alt+F` | 翻译窗口 |
| `Ctrl+Alt+X` | 剪贴板翻译 |
| `Ctrl+Alt+T` | 鼠标穿透开关 |
| `Ctrl+Alt+V` | 语音输入 |

语言（`跟随系统 / 中文 / English`）与主题（`浅色 / 深色`）在 **设置 → 通用** 切换；切换即时生效于全部窗口、托盘与插件宿主消息，无需重启。

## 🧩 插件与技能

插件是宿主监管下的独立可执行程序（Go / Rust / Node / Python / …）：崩溃隔离、权限门禁、空闲回收（或 `keepAlive` 常驻），单行 JSON-RPC 上限 16 MB。从 [`examples/plugin-template/`](examples/plugin-template/) 起步，或阅读 [PLUGINS.md](PLUGINS.md) 完整指南。

| 示例 | 展示内容 |
|------|----------|
| [`examples/demo.echo`](examples/demo.echo/) | 命令、工具栏、配置、事件、工具、UI 面板 |
| [`examples/nowqs.notes`](examples/nowqs.notes/) | 便签/待办/提醒 + 完整面板 UI |
| [`examples/nowqs.screen`](examples/nowqs.screen/) | 截屏/贴图/识字/翻译/录屏 + 编辑器 |
| [`examples/plugin-template`](examples/plugin-template/) | 双语清单 + i18n 脚手架 |
| [`examples/skill-template`](examples/skill-template/) | 技能编写起点 |

## 🔧 技术栈

- [Wails v3](https://v3.wails.io)（beta.34）+ Go 后端
- Vue 3 + TypeScript + vue-i18n 前端
- Three.js + [`@pixiv/three-vrm`](https://github.com/pixiv/three-vrm) 渲染
- 宿主/托盘/插件宿主消息共享 Go `i18n` 包
- 插件为进程外 Node（或任意语言）sidecar

## 📚 文档

- [PLUGINS.md](PLUGINS.md)——插件清单 schema、RPC 协议、生命周期、权限
- [SKILLS.md](SKILLS.md)——技能格式与内置技能
- [frontend/README.md](frontend/README.md)——前端结构、窗口路由、主题/多语言
- `DEVELOPMENT.md`——主设计文档与实现记录（位于上级工作区目录，不在本仓库内）

## 🗺️ 当前限制

- VRMA 动画片段尚未接入（情绪/动作标签驱动基础表情）；音素级口型待做。
- NSIS 安装包路径未验证；请使用便携版 zip 或直接运行构建产物。
- 云端通道需自备 OpenAI 兼容端点与 API Key。
- 移动端构建脚手架存在但非支持目标。

## 📝 改名说明

原名 `vrm-companion` / `VRM Companion`，v0.49 起统一改名为 **NowQsVRMCompanion**。首次启动自动把旧数据目录 `%APPDATA%\vrm-companion` 迁移过来（配置、会话、插件、技能、模型全部保留）。
