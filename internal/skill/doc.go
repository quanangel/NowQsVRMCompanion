// Package skill 汇集技能系统（记录 158 结构重构批 2）：
// SkillService 管理 skills/<id>/SKILL.md 的扫描/解析/启停/删除/zip 安装，
// 并把技能说明注入 LLM 系统提示（toolBridge → 宿主 LLMService）。
// 内置技能 FS 由根 embeds.go 注入（go:embed 相对源文件目录，资源留在仓库根）。
package skill
