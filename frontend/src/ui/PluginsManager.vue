<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import * as PluginService from '../../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import * as WindowService from '../../bindings/nowqsvrmcompanion/internal/window/windowservice'
import type {
  MarketPlugin,
  MarketSettings,
  MarketSourceInfo,
  MarketView,
  PluginInfo,
} from '../../bindings/nowqsvrmcompanion/internal/plugin/models'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const emit = defineEmits<{ (e: 'note', msg: string): void }>()

type Tab = 'market' | 'installed'
const tab = ref<Tab>('market')

const plugins = ref<PluginInfo[]>([])
const pluginError = ref('')
const toolsEnabled = ref(false)
const busy = ref(false)
let noteTimer: ReturnType<typeof setTimeout> | undefined
const unsubs: Array<() => void> = []

const marketView = ref<MarketView | null>(null)
const marketSettings = ref<MarketSettings | null>(null)
const marketLoading = ref(false)
const marketError = ref('')
const marketBusyId = ref('')
const checkingUpdates = ref(false)
const savingSources = ref(false)
const marketSearch = ref('')
const marketSourceFilter = ref('all')
const marketOnlyCompatible = ref(false)
const marketShowInstalled = ref(true)
const expandedMarketId = ref('')
const sourcesOpen = ref(false)
const sourcesError = ref('')
const sourceDrafts = ref<MarketSourceInfo[]>([])
const autoCheckDraft = ref(false)

function flash(msg: string) {
  emit('note', msg)
  if (noteTimer) clearTimeout(noteTimer)
  noteTimer = setTimeout(() => {
    noteTimer = undefined
    emit('note', '')
  }, 2500)
}

function cloneSources(list: MarketSourceInfo[] | null | undefined): MarketSourceInfo[] {
  return (list ?? []).map((s) => ({ ...s }))
}

function marketKey(p: MarketPlugin): string {
  return `${p.sourceId}:${p.id}`
}

const marketPlugins = computed<MarketPlugin[]>(() => marketView.value?.plugins ?? [])
const updateCount = computed(() => marketPlugins.value.filter((p) => p.compatible && p.updateAvailable).length)
const updatesById = computed<Record<string, MarketPlugin>>(() => {
  const out: Record<string, MarketPlugin> = {}
  for (const p of marketPlugins.value) {
    if (p.compatible && p.updateAvailable) out[p.id] = p
  }
  return out
})
const sourceWarnings = computed(() => (marketView.value?.sources ?? []).filter((s) => s.enabled && (!s.ok || !!s.error)))
const filteredMarketPlugins = computed<MarketPlugin[]>(() => {
  const q = marketSearch.value.trim().toLowerCase()
  return marketPlugins.value.filter((p) => {
    if (marketSourceFilter.value !== 'all' && p.sourceId !== marketSourceFilter.value) return false
    if (marketOnlyCompatible.value && !p.compatible) return false
    if (!marketShowInstalled.value && p.installed) return false
    if (!q) return true
    const haystack = [p.name, p.id, p.description, p.author, ...(p.tags ?? []), ...(p.commands ?? [])]
      .join(' ')
      .toLowerCase()
    return haystack.includes(q)
  })
})

function platformsLabel(p: MarketPlugin): string {
  const list = p.platforms ?? []
  return list.length > 0 ? list.join(' / ') : t('plugins.market.allPlatforms')
}

async function loadPlugins(refresh = false) {
  pluginError.value = ''
  try {
    plugins.value = (refresh ? await PluginService.Reload() : await PluginService.ListPlugins()) ?? []
  } catch (e) {
    pluginError.value = t('plugins.readFailed', { err: e })
  }
}

async function loadMarket(force = false) {
  marketLoading.value = true
  marketError.value = ''
  try {
    marketView.value = await PluginService.GetMarketPlugins(force)
  } catch (e) {
    marketError.value = t('plugins.market.loadFailed', { err: e })
  } finally {
    marketLoading.value = false
  }
}

async function loadMarketSettings() {
  try {
    const ms = await PluginService.GetMarketSettings()
    marketSettings.value = ms
    sourceDrafts.value = cloneSources(ms.sources)
    autoCheckDraft.value = !!ms.autoCheckUpdates
  } catch (e) {
    marketError.value = t('plugins.market.loadFailed', { err: e })
  }
}

async function initMarket() {
  await loadMarketSettings()
  await loadMarket(!!autoCheckDraft.value)
}

async function refreshMarket() {
  await loadMarket(true)
}

async function checkUpdates() {
  if (checkingUpdates.value) return
  checkingUpdates.value = true
  marketError.value = ''
  try {
    const view = await PluginService.CheckPluginUpdates()
    marketView.value = view
    const n = (view?.plugins ?? []).filter((p) => p.compatible && p.updateAvailable).length
    flash(n > 0 ? t('plugins.market.updatesFound', { n }) : t('plugins.market.upToDate'))
  } catch (e) {
    marketError.value = t('plugins.market.loadFailed', { err: e })
  } finally {
    checkingUpdates.value = false
  }
}

async function openSources() {
  if (savingSources.value) return
  sourcesError.value = ''
  // 每次打开都从已保存的设置重新填充，取消即放弃未保存修改
  await loadMarketSettings()
  sourcesOpen.value = true
}

function closeSources() {
  if (savingSources.value) return
  sourcesOpen.value = false
  sourcesError.value = ''
}

async function saveSources() {
  if (savingSources.value) return
  savingSources.value = true
  sourcesError.value = ''
  try {
    await PluginService.SaveMarketSettings(
      sourceDrafts.value.map((s) => ({
        id: s.id,
        name: s.name,
        url: s.url,
        enabled: s.enabled,
        official: s.official,
        displayName: s.displayName,
      })),
      autoCheckDraft.value,
    )
    await loadMarketSettings()
    await loadMarket(true)
    sourcesOpen.value = false
    flash(t('plugins.market.sourceSaved'))
  } catch (e) {
    sourcesError.value = t('plugins.market.saveFailed', { err: e })
  } finally {
    savingSources.value = false
  }
}

async function resetSources() {
  if (savingSources.value) return
  savingSources.value = true
  sourcesError.value = ''
  try {
    const ms = await PluginService.ResetMarketSources()
    marketSettings.value = ms
    sourceDrafts.value = cloneSources(ms.sources)
    autoCheckDraft.value = !!ms.autoCheckUpdates
    await loadMarket(true)
    flash(t('plugins.market.resetDone'))
  } catch (e) {
    sourcesError.value = t('plugins.market.saveFailed', { err: e })
  } finally {
    savingSources.value = false
  }
}

function addSource() {
  sourcesError.value = ''
  if (sourceDrafts.value.length >= 16) {
    sourcesError.value = t('plugins.market.sourceLimit', { n: 16 })
    return
  }
  sourceDrafts.value.push({
    id: '',
    name: '',
    url: '',
    enabled: true,
    official: false,
    displayName: '',
  })
}

function removeSource(index: number) {
  sourceDrafts.value.splice(index, 1)
}

async function installMarket(p: MarketPlugin) {
  if (marketBusyId.value) return
  marketBusyId.value = marketKey(p)
  marketError.value = ''
  try {
    const res = await PluginService.InstallFromMarket(p.sourceId, p.id)
    // 后端已按目标插件增量重载并广播 plugins:changed；这里只重取列表，不再调 Reload() 停掉全部插件
    await Promise.all([loadPlugins(), loadMarket(false)])
    flash(t('plugins.market.installedToast', { name: p.name || p.id, version: res.version }))
  } catch (e) {
    marketError.value = t('plugins.market.actionFailed', { err: e })
  } finally {
    marketBusyId.value = ''
  }
}

async function updateMarket(p: MarketPlugin) {
  if (marketBusyId.value) return
  const inst = plugins.value.find((x) => x.id === p.id)
  if (inst?.running && !window.confirm(t('plugins.confirmUpdateRunning', { name: p.name || p.id }))) return
  marketBusyId.value = marketKey(p)
  marketError.value = ''
  try {
    const res = await PluginService.UpdatePlugin(p.sourceId, p.id)
    await Promise.all([loadPlugins(), loadMarket(false)])
    flash(t('plugins.market.updatedToast', { name: p.name || p.id, version: res.version }))
  } catch (e) {
    marketError.value = t('plugins.market.actionFailed', { err: e })
  } finally {
    marketBusyId.value = ''
  }
}

async function uninstallPlugin(p: PluginInfo) {
  if (busy.value || marketBusyId.value) return
  const confirmKey = p.running ? 'plugins.confirmUninstallRunning' : 'plugins.confirmUninstall'
  if (!window.confirm(t(confirmKey, { name: p.name || p.id }))) return
  busy.value = true
  pluginError.value = ''
  try {
    await PluginService.UninstallPlugin(p.id)
    await loadPlugins()
    await loadMarket(false)
    flash(t('plugins.market.uninstalledToast', { name: p.name || p.id }))
  } catch (e) {
    pluginError.value = t('plugins.market.uninstallFailed', { err: e })
  } finally {
    busy.value = false
  }
}

async function togglePluginSettings(p: PluginInfo) {
  try {
    await WindowService.TogglePluginSettings(p.id, p.name)
  } catch (e) {
    pluginError.value = t('plugins.openSettingsFailed', { err: e })
  }
}

async function togglePluginPanel(p: PluginInfo) {
  try {
    await PluginService.TogglePanel(p.id)
  } catch (e) {
    pluginError.value = t('plugins.openPanelFailed', { err: e })
  }
}

async function saveToolsEnabled() {
  try {
    await PluginService.SetToolsEnabled(toolsEnabled.value)
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function togglePlugin(p: PluginInfo, enabled: boolean) {
  try {
    await PluginService.SetEnabled(p.id, enabled)
    await loadPlugins()
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function openPluginsDir() {
  try {
    await PluginService.OpenPluginsDir()
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function installPluginZip(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  busy.value = true
  try {
    const buf = new Uint8Array(await file.arrayBuffer())
    let bin = ''
    const step = 0x8000
    for (let i = 0; i < buf.length; i += step) {
      bin += String.fromCharCode(...buf.subarray(i, i + step))
    }
    const id = await PluginService.InstallZipBase64(file.name, btoa(bin))
    await loadPlugins()
    await loadMarket(false)
    flash(t('plugins.installed', { id }))
  } catch (err) {
    pluginError.value = t('common.installFailed', { err })
  } finally {
    busy.value = false
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && sourcesOpen.value) closeSources()
}

onMounted(() => {
  void loadPlugins()
  void PluginService.ToolsEnabled().then((v) => (toolsEnabled.value = !!v)).catch(() => undefined)
  void initMarket()
  window.addEventListener('keydown', onKeydown)
  unsubs.push(
    Events.On('plugins:changed', () => {
      void loadPlugins()
    }),
  )
})

onBeforeUnmount(() => {
  if (noteTimer) clearTimeout(noteTimer)
  window.removeEventListener('keydown', onKeydown)
  for (const off of unsubs) off()
})
</script>

<template>
  <div class="plugins-tabs">
    <button :class="{ active: tab === 'market' }" @click="tab = 'market'">
      {{ t('plugins.tabMarket') }}
      <span v-if="updateCount > 0" class="plugins-tab-badge">{{ updateCount }}</span>
    </button>
    <button :class="{ active: tab === 'installed' }" @click="tab = 'installed'">
      {{ t('plugins.tabInstalled') }}
      <span class="p-fb">{{ plugins.length }}</span>
    </button>
  </div>

  <section v-if="tab === 'market'" class="sec market-panel">
    <div class="row market-toolbar">
      <input v-model="marketSearch" class="market-search" :placeholder="t('plugins.market.searchPlaceholder')" />
      <select v-model="marketSourceFilter" class="market-source-filter">
        <option value="all">{{ t('plugins.market.sourceFilterAll') }}</option>
        <option v-for="s in marketView?.sources ?? []" :key="s.id" :value="s.id">{{ s.name }}</option>
      </select>
      <label class="check">
        <input v-model="marketOnlyCompatible" type="checkbox" />
        {{ t('plugins.market.onlyCompatible') }}
      </label>
      <label class="check">
        <input v-model="marketShowInstalled" type="checkbox" />
        {{ t('plugins.market.showInstalled') }}
      </label>
    </div>
    <div class="row">
      <button class="mini-btn" :disabled="marketLoading || !!marketBusyId" @click="refreshMarket">
        {{ t('settings.refresh') }}
      </button>
      <button class="mini-btn" :disabled="checkingUpdates || !!marketBusyId" @click="checkUpdates">
        {{ checkingUpdates ? t('plugins.market.checking') : t('plugins.market.checkUpdates') }}
      </button>
      <button class="mini-btn" @click="openSources">{{ t('plugins.market.manageSources') }}</button>
      <span v-if="marketView?.fetchedAt" class="hint">{{ marketView.fetchedAt }}</span>
    </div>

    <div v-for="s in sourceWarnings" :key="'w-' + s.id" class="hint market-warning">
      {{
        s.ok
          ? t('plugins.market.cacheWarning', { name: s.name, err: s.error })
          : t('plugins.market.sourceFailed', { name: s.name, err: s.error })
      }}
    </div>
    <div v-if="marketError" class="hint market-warning">{{ marketError }}</div>

    <!-- 仅列表区域滚动：搜索/筛选/操作按钮固定在顶部，标签页与底部状态栏不动 -->
    <div class="plugins-scroll market-list">
      <div v-if="marketLoading" class="hint">{{ t('plugins.market.loading') }}</div>
      <div v-else-if="filteredMarketPlugins.length === 0" class="hint">
        {{ marketPlugins.length === 0 ? t('plugins.market.empty') : t('plugins.market.noMatch') }}
      </div>
      <div
        v-for="p in filteredMarketPlugins"
        :key="marketKey(p)"
        class="plugin-card market-card"
        :class="{ incompatible: !p.compatible }"
      >
        <div class="market-card-head">
          <div class="market-card-title">
            <span class="market-card-name">{{ p.name || p.id }}</span>
            <span class="p-fb">v{{ p.version }}</span>
            <span class="market-badge source">{{ p.sourceName }}</span>
            <span v-if="p.installed" class="market-badge installed">{{ t('plugins.market.installed') }}</span>
            <span v-if="p.compatible && p.updateAvailable" class="market-badge update">
              {{ t('plugins.market.updateAvailable', { version: p.version }) }}
            </span>
            <span v-if="!p.compatible" class="market-badge danger">{{ t('plugins.market.incompatible') }}</span>
          </div>
          <div class="market-card-actions">
            <button
              v-if="p.compatible && p.updateAvailable"
              class="mini-btn update-btn"
              :disabled="!!marketBusyId"
              @click="updateMarket(p)"
            >
              {{ marketBusyId === marketKey(p) ? t('plugins.market.updating') : t('plugins.market.update') }}
            </button>
            <button
              v-else-if="p.compatible && !p.installed"
              class="mini-btn primary"
              :disabled="!!marketBusyId"
              @click="installMarket(p)"
            >
              {{ marketBusyId === marketKey(p) ? t('plugins.market.installing') : t('plugins.market.install') }}
            </button>
            <button class="mini-btn" @click="expandedMarketId = expandedMarketId === marketKey(p) ? '' : marketKey(p)">
              {{ expandedMarketId === marketKey(p) ? t('plugins.market.hideDetails') : t('plugins.market.details') }}
            </button>
          </div>
        </div>
        <div v-if="!p.compatible && p.incompatibleReason" class="hint market-warning">{{ p.incompatibleReason }}</div>
        <div v-if="expandedMarketId === marketKey(p)" class="market-details">
          <div v-if="p.description" class="market-card-desc">{{ p.description }}</div>
          <div class="market-card-meta">
            <span v-if="p.author">{{ t('plugins.market.author') }}: {{ p.author }}</span>
            <span>{{ t('plugins.market.platforms') }}: {{ platformsLabel(p) }}</span>
            <span v-if="(p.tags ?? []).length">{{ (p.tags ?? []).join(' · ') }}</span>
          </div>
          <div v-if="p.changelog"><b>{{ t('plugins.market.changelog') }}</b>: {{ p.changelog }}</div>
          <div v-if="(p.commands ?? []).length">
            <b>{{ t('plugins.market.commands') }}</b>: {{ (p.commands ?? []).map((c) => '/' + c).join(' ') }}
          </div>
          <div v-if="(p.permissions ?? []).length">
            <b>{{ t('plugins.market.permissions') }}</b>: {{ (p.permissions ?? []).join(', ') }}
          </div>
          <div class="hint">
            ID: {{ p.id }} · {{ t('plugins.market.source') }}: {{ p.sourceName }}
            <span v-if="p.minAppVersion"> · {{ t('plugins.market.minAppVersion', { version: p.minAppVersion }) }}</span>
          </div>
        </div>
      </div>
    </div>
  </section>

  <section v-else class="sec installed-panel">
    <h3>{{ t('plugins.section') }}</h3>
    <div class="row">
      <label class="check">
        <input type="checkbox" v-model="toolsEnabled" :disabled="busy" @change="saveToolsEnabled" />
        {{ t('plugins.toolsEnabled') }}
      </label>
      <span class="hint">{{ t('plugins.toolsHint') }}</span>
    </div>
    <div class="row">
      <button class="mini-btn" :disabled="busy" @click="loadPlugins(true)">{{ t('settings.refresh') }}</button>
      <button class="mini-btn" :disabled="busy" @click="openPluginsDir">{{ t('common.openDir') }}</button>
      <label class="mini-btn" :style="{ opacity: busy ? 0.5 : 1 }">
        {{ t('common.installZip') }}
        <input type="file" accept=".zip" style="display: none" :disabled="busy" @change="installPluginZip" />
      </label>
    </div>
    <div class="plugins-scroll installed-list">
      <div v-if="plugins.length === 0" class="hint">{{ t('plugins.empty') }}</div>
      <div v-for="p in plugins" :key="p.id" class="plugin-card">
        <div class="provider-item" :class="{ on: p.enabled }">
          <label class="check">
            <input
              type="checkbox"
              :checked="p.enabled"
              :disabled="busy || !!p.error"
              @change="togglePlugin(p, ($event.target as HTMLInputElement).checked)"
            />
            {{ p.name }}
            <span class="p-fb">v{{ p.version }}</span>
          </label>
          <span class="p-fb plugin-commands">{{ (p.commands ?? []).map((c) => '/' + c.name).join(' ') }}</span>
          <button
            v-if="updatesById[p.id]"
            class="mini-btn update-btn"
            :disabled="busy || !!marketBusyId"
            @click="updateMarket(updatesById[p.id])"
          >
            {{
              marketBusyId === marketKey(updatesById[p.id])
                ? t('plugins.market.updating')
                : t('plugins.market.update')
            }}
          </button>
          <button v-if="p.panel" class="mini-btn" :disabled="busy" @click="togglePluginPanel(p)">{{ t('plugins.panel') }}</button>
          <button class="mini-btn plugin-settings-btn" :disabled="busy" @click="togglePluginSettings(p)">
            {{ t('plugins.settings') }}
          </button>
          <button class="mini-btn danger" :disabled="busy || !!marketBusyId" @click="uninstallPlugin(p)">
            {{ t('plugins.market.uninstall') }}
          </button>
        </div>
        <div v-if="updatesById[p.id]" class="hint">
          {{ t('plugins.market.updateHint', { version: updatesById[p.id].version }) }}
        </div>
      </div>
      <div v-if="pluginError" class="hint market-warning">{{ pluginError }}</div>
      <div v-for="p in plugins.filter((x) => x.error)" :key="p.id + '-err'" class="hint market-warning">
        {{ t('common.itemError', { name: p.name || p.id, err: p.error }) }}
      </div>
    </div>
    <div class="hint">{{ t('plugins.footerHint') }}</div>
  </section>
  <Teleport to="body">
    <div v-if="sourcesOpen" class="modal-backdrop" @click.self="closeSources">
      <div class="modal sources-modal" role="dialog" aria-modal="true">
        <div class="modal-head">
          <span class="modal-title">{{ t('plugins.market.sourcesTitle') }}</span>
          <button class="icon-btn" :title="t('common.close')" :disabled="savingSources" @click="closeSources">
            ×
          </button>
        </div>
        <div class="modal-body">
          <label class="check">
            <input v-model="autoCheckDraft" type="checkbox" />
            {{ t('plugins.market.autoCheck') }}
          </label>
          <div class="hint">{{ t('plugins.market.sourcesHint') }}</div>
          <div v-if="sourceDrafts.length === 0" class="hint">{{ t('plugins.market.noSources') }}</div>
          <div v-for="(s, idx) in sourceDrafts" :key="s.id || 'new-' + idx" class="market-source-row">
            <input v-model="s.enabled" type="checkbox" :title="t('plugins.market.enabled')" />
            <input
              v-model="s.name"
              class="market-source-name"
              :placeholder="s.official ? t('plugins.market.officialName') : t('plugins.market.sourceNamePlaceholder')"
            />
            <input v-model="s.url" class="market-source-url" :placeholder="t('plugins.market.sourceUrlPlaceholder')" />
            <span v-if="s.official" class="market-badge official">{{ t('plugins.market.official') }}</span>
            <button class="mini-btn" @click="removeSource(idx)">{{ t('plugins.market.delete') }}</button>
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="savingSources" @click="addSource">
              + {{ t('plugins.market.addSource') }}
            </button>
          </div>
          <div v-if="sourcesError" class="hint market-warning">{{ sourcesError }}</div>
          <div class="hint">{{ t('plugins.market.thirdPartyHint') }}</div>
        </div>
        <div class="modal-foot">
          <button class="mini-btn" :disabled="savingSources" @click="resetSources">
            {{ t('plugins.market.resetDefaults') }}
          </button>
          <span class="grow"></span>
          <button class="mini-btn" :disabled="savingSources" @click="closeSources">
            {{ t('common.cancel') }}
          </button>
          <button class="mini-btn primary" :disabled="savingSources" @click="saveSources">
            {{ t('plugins.market.saveSources') }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
