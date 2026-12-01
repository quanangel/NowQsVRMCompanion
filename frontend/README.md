# NowQsVRMCompanion 前端

Vue 3 + TypeScript + Vite（rolldown）+ Wails v3 WebView2 多窗口前端。主窗口渲染 Three.js / `@pixiv/three-vrm` 虚拟形象；其余功能各为独立 WebView 窗口，共用同一入口 `src/main.ts`。

## 目录结构

```
frontend/
├── bindings/nowqsvrmcompanion/   # wails3 自动生成的 Go 服务 TS 绑定（勿手改）
├── src/
│   ├── main.ts                   # 唯一入口：按 ?window= 懒加载窗口 + 注入主题/语言
│   ├── i18n/                     # vue-i18n@11：zh.ts 基准词典 / en.ts 对齐 / index.ts
│   ├── App.vue / VRMStage.vue    # 主窗口（VRM 渲染 + 工具栏 + 气泡）
│   ├── SettingsWindow.vue / ui/SettingsPanel.vue
│   ├── ChatWindow.vue / ui/ChatPanel.vue
│   ├── TranslateWindow.vue / ui/TranslatePanel.vue
│   ├── PaletteWindow.vue         # 命令面板
│   ├── PluginsWindow.vue / SkillsWindow.vue
│   ├── PluginPanelWindow.vue     # 插件沙箱 iframe 面板 + postMessage 桥
│   ├── PluginSettingsWindow.vue  # 单插件设置窗
│   ├── agent/                    # 对话编排（core.ts）、history.ts、voice/
│   └── translate/                # 翻译链路 translator.ts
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
- 插件面板桥协议见仓库根 [PLUGINS.md](../PLUGINS.md) §5（init/theme/language/result 等消息）。