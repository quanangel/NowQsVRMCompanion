// Package platform 汇集 OS 胶水层（记录 157 结构重构批 1）：
// 应用日志（applog）、开机自启（autostart）、窗口透明（transparent）、
// 光标/注视（gaze）、系统空闲（idle）、系统语言（syslang）、
// 命令超时（proc_timeout）与 WSLg 环境适配（wslg_linux.go init）。
// 本包不含业务逻辑；main 与业务域包通过导出函数调用。
// 平台变体以 build tags 区分（_windows/_linux/_darwin/_other），
// cgo 文件（transparent_linux/transparent_darwin）随包迁移，构建约束不变。
package platform
