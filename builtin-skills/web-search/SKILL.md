---
name: web-search
description: 使用原生 web_search 工具联网检索最新信息、新闻、文档、实时数据和事实核查
version: 1.0.0
manual: true
---

# 联网搜索

当问题涉及以下内容时，调用 `web_search` 工具：

- 2025 年之后的新闻、事件、产品发布
- 最新文档、版本更新、API 变化
- 实时数据（天气、股价、比分等）
- 事实核查、公司/项目现状
- 社区讨论、GitHub Issue、Stack Overflow 答案

## 用法

工具参数：

```json
{ "query": "具体搜索关键词", "max_results": 5 }
```

- 查询要具体：不要搜「React」，搜「React 19 新特性 破坏性变更」
- 先搜 3-5 条；信息不足再换关键词补搜
- 优先官方文档、GitHub、知名媒体
- 不要编造链接或搜索结果

## 回答要求

- 先给结论，再列关键信息
- 引用来源标题和链接
- 如果搜索结果不足或互相矛盾，明确说明
- 不要只说「我搜到了」，要把结果消化后回答

## 注意

本应用使用原生 `web_search`（Bing RSS），不需要 bash、Chrome 或 Playwright。
不要尝试执行 LobsterAI 的 `search.sh` 或启动本地 Bridge Server。
