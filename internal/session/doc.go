// Package session 汇集多会话持久化（记录 158 结构重构批 2）：
// SessionService 管理 sessions.json（多会话/当前会话/清空），
// HistoryService 只读旧版单会话 history.json，供一次性迁移。
package session
