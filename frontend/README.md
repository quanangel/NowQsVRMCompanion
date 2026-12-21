# NowQsVRMCompanion 前端

Vue 3 + TypeScript + Vite（rolldown）+ Wails v3 WebView2 多窗口前端。主窗口渲染 Three.js / `@pixiv/three-vrm` 虚拟形象；其余功能各为独立 WebView 窗口，共用同一入口 `src/main.ts`。

## 目录结构

```
frontend/
├── bindings/nowqsvrmcompanion/   # wails3 自动生成的 Go 服务 TS 绑定（勿手改）
├── src/
│   ├── main.ts                   # 唯一入口：按 ?window= 懒加载窗口 + 注入主题/语言
│   ├── i18n/                     # vue-i18n@11：zh.ts 基准词典 / en.ts 对齐 / index.ts
│   ├── App.vue                   # 主窗口（VRM 渲染 + 工具栏 + 气泡 + 交互掩码上报 + 跨窗口 stage 事件监听）
│   ├── hitMask.ts                # 主窗交互掩码位图工具（4px 网格、膨胀、base64）
│   ├── SettingsWindow.vue / ui/SettingsPanel.vue
│   ├── ChatWindow.vue / ui/ChatPanel.vue
│   ├── TranslateWindow.vue / ui/TranslatePanel.vue
│   ├── PaletteWindow.vue         # 命令面板
│   ├── PluginsWindow.vue / SkillsWindow.vue
│   ├── PluginPanelWindow.vue     # 插件沙箱 iframe 面板 + postMessage 桥
│   ├── PluginSettingsWindow.vue  # 单插件设置窗
│   ├── history.ts / types.ts     # 会话存取与前端类型
│   ├── stores/app.ts             # 全局 reactive store（config/motions/gateway 等）
│   ├── agent/                    # 对话编排（core.ts）、llmClient.ts、protocol.ts、persona.ts
│   ├── three/                    # VRMStage、AnimationPlayer（VRMA）、MotionPlayer/IdleDriver/ExpressionCtrl/LipSync/current
│   ├── voice/                    # tts.ts、player.ts（WebAudio + 口型回调）、visemes.ts（共振峰分析）、asr/recorder/voiceInput
│   ├── translate/                # 翻译链路 translator.ts / prompts.ts
│   ├── components/               # 通用组件（SuggestInput.vue 等）
│   └── ui/                       # 各面板与管理组件（SettingsPanel/ChatPanel/PluginsManager/SkillsManager/...）
└── vite.config.ts                # codeSplitting：vendor-three / vendor-vue 独立 chunk
```

## 多窗口与懒加载

`main.ts` 读 `?window=` 参数（`settings`/`chat`/`translate`/`palette`/`plugin-panel`/`plugin-settings`/`plugins`/`skills`，缺省为主窗口 `App`），用 `defineAsyncComponent` 按窗口懒加载。`vite.config.ts` 将 three/@pixiv 拆为 `vendor-three`、vue/@wailsio 拆为 `vendor-vue`，使设置/翻译等窗口不加载 three.js（主窗口外加载量约 160KB）。

## 主题与多语言（全窗口统一注入）

- **主题**：`applyTheme()` 读 `ConfigService.GetView()`，写 `document.documentElement.dataset.theme`（`light`/`dark`），驱动 `style.css`。
- **语言**：`applyLanguage()` 读 `ConfigService.EffectiveLanguage()`（`auto` 由宿主按系统 UI 语言解析为 `zh`/`en`），经 `setLocale()` 切换 vue-i18n locale 并同步 `<html lang>`。
- 两者均在启动时注入一次，并订阅 `config:changed` 实时刷新——所有窗口共用入口，故一处生效、切换无需重开。
- 词典：`src/i18n/zh.ts` 为基准、`en.ts` 结构对齐（vue-tsc 强制）；`legacy:false`、`fallbackLocale:'zh'`。非组件 TS 用 `index.ts` 导出的 `t`；组件内用 `useI18n()`。
- 数据不译：persona 默认名/性格、提供商名、插件/技能名与描述、语言 endonym、palette 搜索关键词等保持原文。

## 动作库与口型（v0.107）

- **VRMA 动作库**：`three/AnimationPlayer.ts` 用 GLTFLoader + `VRMAnimationLoaderPlugin` 解析 `.vrma` 并 `createVRMAnimationClip` 适配当前骨架（AnimationMixer、LoopOnce、0.25s fade、结束恢复 normalized 姿态与表情基线）。主窗 `App.vue` 调 `ConfigService.ListMotionModels` / `ReadMotionModel` 后 `stage.setMotionLibrary(list, read)` 注入；`VRMStage.playMotion` 中同名 `.vrma` 优先于内置 nod/shake/wave/cheer，加载失败自动回退程序化动作。
- **跨窗口舞台事件**：对话在独立 `ChatWindow` 运行，`ChatWindow.vue` 载入 `ListMotionModels` 并订阅 `motion:library-changed`；`agent/core.ts` 解析情绪/动作后广播 `stage:emotion` / `stage:motion`，主窗 `App.vue` 监听并调用 `stage.setEmotion` / `stage.playMotion`。设置页动作库刷新广播 `motion:library-changed`，点按试播广播 `motion:preview`（由主窗执行）。
- **口型**：`voice/player.ts` 播放 TTS WAV 时通过 `onViseme` 回调驱动 `stage.setMouthShapes`；`voice/visemes.ts` 对解码 AudioBuffer 做离线短时 FFT（1024 点/10ms hop/Hann 窗）并按 F1/F2 共振峰估算 aa/ee/ih/oh/ou 时间轴（RMS 阈值静音闭嘴）；无时间轴时回退 `AnalyserNode` RMS + 频段口型。

## 主窗透明区域点击穿透（记录 191）

- `three/VRMStage.ts` 在 `renderFrame` 同帧每 200ms 将 WebGL 画布降采样到离屏 2D canvas，取 alpha≥12 的像素生成模型可见位图（`getHitMask()`）；加载/释放模型或 `setView` 时重置采样计时，无模型时清空位图。
- `App.vue` 每 150ms 汇总 `buildHitMask()`：以 `hitMask.ts` 的 `HIT_CELL=4` 网格将模型位图外扩 1 格（`dilateInto`），再 OR 入可见 `.toolbar .tool-btn`/`.bubble`/`.toast` 的 `getBoundingClientRect()` 矩形；仅在掩码变化时把位图 base64 后调用 `WindowService.SetMainHitMask(cols, rows, data)`，并在卸载时清理定时器。
- 宿主 Windows 按全局光标位置动态切换整窗穿透，Linux GTK3 将位图设为 X11 输入形状；前端尚未上报掩码时宿主保持整窗可交互，手动 `ui.clickThrough`（`Ctrl+Alt+T`）仍控制整窗穿透。

## 开发

```bash
npm install
npm run dev        # Vite dev（配合 wails3 dev）
npm run build      # vue-tsc 类型检查 + vite 生产构建
```

修改 Go 导出方法后在仓库根重新生成绑定：

```bash
wails3 generate bindings -clean=true -ts -i
```

## 约定

- 所有用户可见文案走 i18n 词典（`t(...)`），不写硬编码中/英串；开发日志（console.warn 等）用英文字面量、不入库词典。
- en 复数用 pipe 复数形式 + `t(key, named, plural)` 第三参。
- 插件面板桥协议见插件仓库 [NowQsVRMCompanionPlugin/PLUGINS.zh-CN.md](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.zh-CN.md) §5（简体中文；[English](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.md)）（init/theme/language/result 等消息；插件开发文档已迁至插件仓库，本仓库根 `PLUGINS.md` 仅保留跳转入口）。