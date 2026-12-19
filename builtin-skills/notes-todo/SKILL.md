---
name: notes-todo
description: 管理 Markdown 便签、待办清单与定时提醒（增删查改），到点提醒会主动通知用户
version: 1.0.0
---

# 便签 / 待办 / 提醒

当用户提到「记一下 / 便签 / 笔记 / 待办 / 清单 / 提醒我 / 记得叫我 / 别忘了」等意图时，
使用三个插件提供的工具：便签来自 `nowqs.notes`，待办来自 `nowqs.todos`，提醒来自 `nowqs.reminders`。所有工具的参数都放在 `text` 字段里，值为 JSON 字符串。

## 便签（正文支持 Markdown）

- `note_add`：`{"title":"可选标题","body":"Markdown 正文"}` → 返回 id
- `note_list`：`{"query":"可选关键词"}` 或 `{}` 列全部
- `note_get`：`{"id":"n1"}` → 返回 Markdown 全文
- `note_update`：`{"id":"n1","title":"可选","body":"可选"}`
- `note_delete`：`{"id":"n1"}`

## 待办

- `todo_add`：`{"text":"事项","due":"可选 YYYY-MM-DD","priority":"可选 高/中/低"}`
- `todo_list`：`{"filter":"all|open|done"}` 或 `{}`
- `todo_update`：`{"id":"t1","done":true}`（也可改 text/due，due 空串清除）
- `todo_delete`：`{"id":"t1"}`

## 提醒（到点主动通知并朗读）

- `remind_add`：`{"text":"内容","at":"时间"}`；at 支持 `YYYY-MM-DD HH:mm`、`HH:mm`（今天，已过则明天）、`+10m`、`+2h`
- `remind_list`：`{}`
- `remind_update`：`{"id":"r1","text":"可选","at":"可选"}`；改时间后重新待触发
- `remind_delete`：`{"id":"r1"}`

## 使用约定

1. 修改/删除前先 `*_list` 或 `*_get` 拿到 id，不要猜 id。
2. 用户说「提醒我 X」但没给时间时，先问清时间再 `remind_add`；相对时间（「10 分钟后」）用 `+10m`。
3. 便签正文尽量用 Markdown 组织（标题/列表/代码块），`note_get` 读到的原文可直接引用。
4. 操作完成后用一句话确认结果（含 id 与关键内容），不要复述整份列表，除非用户要求查看。
5. 这些工具由本地插件进程执行，数据保存在本机，不涉及云端。