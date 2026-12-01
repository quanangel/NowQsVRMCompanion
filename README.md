# NowQsVRMCompanion

支持 VRM 模型的 Windows 桌面伴侣 Agent：桌面宠物 + 本地/云端 LLM + 语音 + 插件/技能。

> 原名 `vrm-companion` / `VRM Companion`，v0.49 起统一改名为 **NowQsVRMCompanion**。
> 首次启动会自动把旧配置目录 `%APPDATA%\vrm-companion` 迁移到 `%APPDATA%\NowQsVRMCompanion`（配置、会话、插件、技能、模型全部保留）。

## 技术栈

- Wails v3（beta.34）+ Go 后端
- Vue 3 + TypeScript 前端
- Three.js + `@pixiv/three-vrm` 渲染
- 双通道 LLM：Ollama（本地）+ OpenAI 兼容（云端），「仅本地」隐私锁，API Key DPAPI 加密
- TTS：SAPI / OpenAI / VOICEVOX；ASR：SAPI / Whisper
- 多语言：中/英（前端 vue-i18n + 宿主共享 `i18n` 包），默认跟随系统，设置→通用可切换（v0.100–v0.102）
- 插件：进程外 sidecar + NDJSON JSON-RPC（见 [PLUGINS.md](PLUGINS.md)）
- 技能：纯文本 `SKILL.md`（见 [SKILLS.md](SKILLS.md)）

## 构建

```bash
# 前端依赖
cd frontend && npm install && cd ..

# 开发模式
wails3 dev

# 生产构建（产物 bin/NowQsVRMCompanion.exe）
wails3 build

# 便携版 zip（dist/NowQsVRMCompanion-portable.zip）
task package:portable
```

修改 Go 导出方法后需要重新生成前端绑定：

```bash
wails3 generate bindings -clean=true -ts -i
```

## 运行

双击 `bin/NowQsVRMCompanion.exe`。首次启动自动创建配置目录：

```
%APPDATA%\NowQsVRMCompanion\
├── config.json     # 设置（API Key 为 DPAPI 加密）
├── sessions.json   # 多会话对话历史
├── models\         # .vrm 模型
├── plugins\        # 插件（见 PLUGINS.md）
└── skills\         # 技能（见 SKILLS.md，内置 find-skills / image-prompt / web-search / notes-todo）
```

默认快捷键：`Ctrl+Shift+Space` 命令面板，`Ctrl+Alt+C` 对话，`Ctrl+Alt+H` 显示/隐藏，`Ctrl+Alt+S` 设置，`Ctrl+Alt+F` 翻译窗口，`Ctrl+Alt+X` 剪贴板翻译，`Ctrl+Alt+T` 鼠标穿透，`Ctrl+Alt+V` 语音输入。

界面语言与主题在 **设置 → 通用** 切换：语言 `跟随系统 / 中文 / English`（默认跟随系统），主题 `浅色 / 深色`；切换即时生效于全部窗口、托盘与插件宿主消息，无需重启。

## 文档

- 主文档与实现记录：上级工作区目录 `DEVELOPMENT.md`（位于本仓库之外，不随仓库入 git）
- 插件开发：[PLUGINS.md](PLUGINS.md)
- 技能格式与内置技能：[SKILLS.md](SKILLS.md)
- 示例：`examples/plugin-template/`、`examples/skill-template/`、`examples/demo.echo/`
