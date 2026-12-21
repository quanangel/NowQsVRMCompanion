# NowQsVRMCompanion Plugin Development Guide (Moved) / 插件开发指南（已迁移）

简体中文 | [English](#english)

## 简体中文

本文档已迁移至独立插件仓库 [NowQsVRMCompanionPlugin](http://git.nowqs.top/NowQs/vrm-companion-plugin.git) 维护，请阅读：

- **[PLUGINS.zh-CN.md — 插件开发指南（简体中文）](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.zh-CN.md)**
- **[PLUGINS.md — Plugin Development Guide (English)](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.md)**

本文件仅保留跳转入口，避免主程序仓库中的旧链接失效。插件源码、`plugin-template`、官方市场索引 `market/index.json` 与插件开发文档现均在插件仓库维护；主程序不内置、不自动播种插件。

宿主侧插件实现仍位于本仓库：`internal/plugin`（清单解析、发现、生命周期、NDJSON RPC、zip 安装与市场源）、`internal/window`（面板与子页面窗口）、`internal/shortcut`（插件全局快捷键）与 `internal/agent`（LLM 工具桥）。

## English

This document has moved to the standalone plugin repository [NowQsVRMCompanionPlugin](http://git.nowqs.top/NowQs/vrm-companion-plugin.git). Read the maintained guide there:

- **[PLUGINS.md — Plugin Development Guide (English)](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.md)**
- **[PLUGINS.zh-CN.md — 插件开发指南（简体中文）](http://git.nowqs.top/NowQs/vrm-companion-plugin.git/src/branch/main/PLUGINS.zh-CN.md)**

This file remains only as a redirect so old links in the main repository do not break. Plugin sources, `plugin-template`, the official market index `market/index.json` and plugin development documentation are now maintained in the plugin repository; the main app no longer bundles or auto-seeds plugins.

The host-side plugin implementation still lives in this repository: `internal/plugin` (manifest parsing, discovery, lifecycle, NDJSON RPC, zip installation and market sources), `internal/window` (panels and sub-page windows), `internal/shortcut` (plugin global shortcuts) and `internal/agent` (LLM tool bridge).
