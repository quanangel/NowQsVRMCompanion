# 技能（Skills）

技能是一段写给模型的行为说明：安装后，对话中的模型可以按这份说明来完成任务（润色、写作、总结、特定格式输出等）。

技能**不是插件**：
- 插件是可执行进程，能注册命令/工具/面板
- 技能只是 `SKILL.md` 文本，不会执行代码，也不会访问文件系统

## 1. 目录格式

```
%APPDATA%\NowQsVRMCompanion\skills\<id>\
└── SKILL.md
```

Linux 下技能目录为 `~/.config/NowQsVRMCompanion/skills/`；macOS 下为 `~/Library/Application Support/NowQsVRMCompanion/skills/`（下文 `%APPDATA%\NowQsVRMCompanion\` 路径同理）。

也可以附带参考资料（当前版本只会读取 `SKILL.md`，其他文件留作后续扩展）：

```
<id>/
├── SKILL.md
├── references/
└── assets/
```

## 2. SKILL.md 格式

```markdown
---
name: text-polish
description: 把用户提供的文字润色成自然、简洁、得体的表达
version: 1.0.0
---

# 文字润色

1. 保留原意和关键信息
2. 让表达更自然、简洁
3. 输出改写后的文本
```

| 字段 | 必需 | 说明 |
|------|------|------|
| `name` | 否 | 显示名；安装 zip 时也会用它生成 id（转小写、空格转连字符） |
| `description` | 否 | 一句话说明，用于技能列表和自动选择 |
| `version` | 否 | 默认 `1.0.0` |
| `---` 之间的内容 | — | 简单 YAML frontmatter，按 `key: value` 逐行解析 |

`---` 之后的正文就是注入给模型的技能说明。

## 3. 安装

### 内置技能

应用首次启动会自动安装内置技能 **`find-skills`**（技能发现，手动）、**`image-prompt`**（图片生成提示词，自动）、**`web-search`**（联网搜索，手动）与 **`notes-todo`**（便签/待办/提醒，自动，经 `nowqs.notes` / `nowqs.todos` / `nowqs.reminders` 三个插件工具）到：

```
%APPDATA%\NowQsVRMCompanion\skills\find-skills\
%APPDATA%\NowQsVRMCompanion\skills\image-prompt\
%APPDATA%\NowQsVRMCompanion\skills\web-search\
%APPDATA%\NowQsVRMCompanion\skills\notes-todo\
```

其中 `find-skills` 来自 `bytedance/deer-flow` 的 `skills/public/find-skills`，并附带了适用于 NowQsVRMCompanion 的使用说明。内置技能删除后不会自动恢复；需要时可重新安装 zip。

### 方式一：zip 安装

设置 → 技能 → **安装 zip**。

要求：
- zip 内包含 `SKILL.md`，位于根目录或单层子目录（如 `my-skill/SKILL.md`）
- 大小 ≤ 32MB
- 同名技能会被覆盖

### 方式二：目录安装

把技能目录放到：

```
%APPDATA%\NowQsVRMCompanion\skills\<id>\
```

然后 设置 → 技能 → **刷新**。

## 4. 在对话中使用

### 手动调用（推荐）

```
/skill <id> [你的请求]
```

例如：

```
/skill text-polish 帮我把这句话改得礼貌一点：你明天必须把报告交给我
```

- 带请求：加载技能并立即发送这条请求
- 不带请求：只启用技能，之后的消息会持续带上这份说明
- `/skill off`（别名 `clear` / `关闭`）：关闭当前技能
- `/skill` 或 `/skills`：查看已安装技能列表与当前技能

技能在当前对话窗口内保持启用，直到输入 `/skill off` 或切换到另一个技能。重新打开应用后不会保留。

### 自动选择

设置 → 技能 → 勾选「允许模型自动选择技能」。

开启后，模型可以通过一次工具调用读取技能说明并继续回答。注意：
- 工具调用是**非流式**的，可能比普通对话慢
- 当前只支持**一轮工具调用**；技能说明中的复杂多步工具流程暂不能自动执行
- 模型能力较弱时可能不会主动选择技能，建议使用 `/skill` 手动调用

## 5. 管理

设置 → 技能：

- 启用/禁用：禁用后不会出现在 `/skills`，也不能被调用
- 删除：删除技能目录（不可撤销）
- 打开目录：手动查看或替换技能文件
- 刷新：识别手动放入的技能

## 6. 限制与安全

- 技能只注入文本，不执行脚本、不读取工作区文件
- `SKILL.md` 注入内容上限约 12000 字符，超出会截断
- 技能说明会被放进系统提示，请只安装可信来源的技能
- 注入时的脚手架文案（「你正在使用技能「X」」/ "You are using the skill X"、技能说明头、截断后缀、`use_skill` 工具描述）跟随界面语言（中/英，v0.102）；技能自身 `name`/`description`/正文视为数据，不翻译
- 当前不支持技能之间的依赖、版本升级和签名校验

## 7. 模板

仓库 `examples/skill-template/SKILL.md` 提供了一个可直接复制的「文字润色」技能。
