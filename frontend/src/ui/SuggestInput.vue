<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'

// 带全量候选菜单的文本输入：datalist 会按输入框已有内容过滤候选
// （预填当前值时下拉只剩匹配项），故用自定义菜单展示全部选项，同时保留自由文本。
withDefaults(
  defineProps<{
    modelValue: string
    options: string[]
    disabled?: boolean
    placeholder?: string
    loading?: boolean
    emptyText?: string
  }>(),
  { disabled: false, placeholder: '', loading: false, emptyText: '暂无候选' },
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
  (e: 'change'): void
  (e: 'toggle'): void
}>()

const open = ref(false)
const rootRef = ref<HTMLDivElement | null>(null)

function onDocPointerDown(e: PointerEvent) {
  if (rootRef.value && !rootRef.value.contains(e.target as Node)) open.value = false
}

watch(open, (o) => {
  if (o) document.addEventListener('pointerdown', onDocPointerDown)
  else document.removeEventListener('pointerdown', onDocPointerDown)
})

onBeforeUnmount(() => document.removeEventListener('pointerdown', onDocPointerDown))

function toggle() {
  open.value = !open.value
  if (open.value) emit('toggle')
}

function pick(v: string) {
  emit('update:modelValue', v)
  emit('change')
  open.value = false
}

function onInput(e: Event) {
  emit('update:modelValue', (e.target as HTMLInputElement).value)
}
</script>

<template>
  <div class="model-picker" ref="rootRef" @keydown.esc="open = false">
    <input
      :value="modelValue"
      :disabled="disabled"
      :placeholder="placeholder"
      @input="onInput"
      @change="emit('change')"
    />
    <button
      class="mini-btn picker-toggle"
      :disabled="disabled"
      :title="loading ? '正在加载候选列表…' : '展开候选列表'"
      @click="toggle"
    >▾</button>
    <div v-if="open" class="model-menu">
      <div v-if="loading" class="model-menu-empty">加载中…</div>
      <div v-else-if="options.length === 0" class="model-menu-empty">{{ emptyText }}</div>
      <button
        v-for="o in options"
        :key="o"
        class="model-item"
        :class="{ active: o === modelValue }"
        @click="pick(o)"
      >{{ o }}</button>
    </div>
  </div>
</template>