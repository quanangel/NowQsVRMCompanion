// Package clipboard 汇集剪贴板读取（记录 158 结构重构批 2）：
// ClipboardService 供命令面板读取系统剪贴板文本；
// 各平台读取命令（clipboard_proc_*.go）随包内聚，超时经 internal/platform。
package clipboard
