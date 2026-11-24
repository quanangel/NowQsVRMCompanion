<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ text: string }>()

function escapeHtml(input: string): string {
  return input.replace(/[&<>"']/g, (ch) => {
    switch (ch) {
      case '&': return '&amp;'
      case '<': return '&lt;'
      case '>': return '&gt;'
      case '"': return '&quot;'
      case "'": return '&#39;'
      default: return ch
    }
  })
}

function inline(input: string): string {
  return input
    .replace(/`([^`]+)`/g, '<code>$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
    .replace(/(^|[^*])\*([^*\n]+)\*(?!\*)/g, '$1<em>$2</em>')
    .replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noreferrer">$1</a>')
}

function renderMarkdown(source: string): string {
  const codeBlocks: string[] = []
  const withPlaceholders = source.replace(codeBlockRe, (_full, _lang, code: string) => {
    const idx = codeBlocks.length
    const body = escapeHtml(code.replace(/\n$/, ''))
    codeBlocks.push(`<pre class="md-pre"><code>${body}</code></pre>`)
    return `\n\u0000CODE${idx}\u0000\n`
  })

  const escaped = escapeHtml(withPlaceholders)
  const lines = escaped.split('\n')
  const html: string[] = []
  let paragraph: string[] = []
  let list: { type: 'ul' | 'ol'; items: string[] } | null = null

  const flushParagraph = () => {
    if (paragraph.length) {
      html.push(`<p>${inline(paragraph.join('<br>'))}</p>`)
      paragraph = []
    }
  }
  const flushList = () => {
    if (list) {
      const tag = list.type
      html.push(`<${tag}>${list.items.map((it) => `<li>${inline(it)}</li>`).join('')}</${tag}>`)
      list = null
    }
  }

  for (const rawLine of lines) {
    const line = rawLine.trim()
    const placeholder = line.match(/^\u0000CODE(\d+)\u0000$/)
    if (placeholder) {
      flushParagraph()
      flushList()
      html.push(codeBlocks[Number(placeholder[1])] ?? '')
      continue
    }
    if (!line) {
      flushParagraph()
      flushList()
      continue
    }
    const heading = line.match(/^(#{1,6})\s+(.*)$/)
    if (heading) {
      flushParagraph()
      flushList()
      const level = heading[1].length
      html.push(`<h${level}>${inline(heading[2])}</h${level}>`)
      continue
    }
    if (/^(-{3,}|\*{3,})$/.test(line)) {
      flushParagraph()
      flushList()
      html.push('<hr>')
      continue
    }
    if (line.startsWith('> ')) {
      flushParagraph()
      flushList()
      html.push(`<blockquote>${inline(line.slice(2))}</blockquote>`)
      continue
    }
    const ul = line.match(/^[-*+]\s+(.*)$/)
    const ol = line.match(/^\d+\.\s+(.*)$/)
    if (ul || ol) {
      flushParagraph()
      const type = ul ? 'ul' : 'ol'
      if (!list || list.type !== type) {
        flushList()
        list = { type, items: [] }
      }
      list.items.push((ul ? ul[1] : ol![1]) ?? '')
      continue
    }
    flushList()
    paragraph.push(line)
  }
  flushParagraph()
  flushList()
  return html.join('')
}

// 流式增量渲染：文本追加时，「最后一个空行」之前的块已定型。
// 定型判定与渲染器用同一围栏配对正则：区域内所有 ``` 必须恰好配对成完整代码块，
// 防止跨边界配对（如行内 ```a```b）导致增量与全量渲染结果不一致。
// 缓存已定型前缀的 HTML，每次 token 只校验/重渲染新增部分；
// 文本非追加变化（协议标签剥离、切换会话）时前缀匹配失败，自动退回全量渲染。
const codeBlockRe = /```([^\n`]*)\n([\s\S]*?)```/g

let cache: { stable: string; html: string } | null = null

function regionStable(region: string): boolean {
  return !region.replace(codeBlockRe, '').includes('```')
}

// 从 from 起找最后一个可定型的空行边界；无新边界时保持 from。
function lastStableBoundary(text: string, from: number): string {
  let idx = text.lastIndexOf('\n\n')
  while (idx >= 0 && idx + 2 > from) {
    if (regionStable(text.slice(from, idx + 2))) {
      return text.slice(0, idx + 2)
    }
    idx = text.lastIndexOf('\n\n', idx - 1)
  }
  return text.slice(0, from)
}

const html = computed(() => {
  const text = props.text
  const from = cache && cache.stable && text.startsWith(cache.stable) ? cache.stable.length : 0
  const stable = lastStableBoundary(text, from)
  let prefixHtml = from > 0 && cache ? cache.html : ''
  if (stable.length > from) {
    prefixHtml += renderMarkdown(stable.slice(from))
  }
  cache = stable ? { stable, html: prefixHtml } : null
  return prefixHtml + renderMarkdown(text.slice(stable.length))
})
</script>

<template>
  <div class="md" v-html="html"></div>
</template>
