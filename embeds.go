package main

import "embed"

// embeds.go（记录 157-160 结构重构）：go:embed 集中声明。
// go:embed 路径相对于本文件所在目录（仓库根），因此资源目录保留在根；
// 域包（skill/plugin）通过构造参数注入 fs.FS，不直接持有 embed。

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/windows/icon.ico
var trayIconICO []byte

// Linux StatusNotifier 的 iconToPX 仅解码 PNG（喂 ICO 会转换失败→空白图标），
// macOS NSImage 同样 PNG 更稳；Windows 保留多尺寸 ICO 保证托盘清晰度。
//
//go:embed build/tray.png
var trayIconPNG []byte

//go:embed builtin-skills
var builtinSkillsFS embed.FS

// 示例插件已迁移至独立仓库 NowQsVRMCompanionPlugin（记录 178），主程序不再
// 嵌入或自动播种插件；插件由用户手动复制到插件目录或通过 zip 安装。
