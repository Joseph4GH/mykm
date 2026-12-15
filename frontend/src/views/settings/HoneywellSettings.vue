<template>
  <div class="honeywell-settings">
    <div class="section-header">
      <h2>{{ t('honeywell.title') }}</h2>
      <p class="section-description">{{ t('honeywell.description') }}</p>
    </div>

    <!-- 1. Site connection: base URL + PAT, shared by Confluence and Jira -->
    <section class="hv-card">
      <header class="hv-card__header">
        <div>
          <h3 class="hv-card__title">{{ t('honeywell.connection.title') }}</h3>
          <p class="hv-card__subtitle">{{ t('honeywell.connection.subtitle') }}</p>
        </div>
        <a
          class="hv-link"
          href="https://id.atlassian.com/manage-profile/security/api-tokens"
          target="_blank"
          rel="noopener"
        >
          {{ t('honeywell.connection.createToken') }}
          <t-icon name="link" class="hv-link__icon" />
        </a>
      </header>

      <div class="hv-form">
        <div class="form-item">
          <label class="form-label required">{{ t('honeywell.connection.siteUrl') }}</label>
          <t-input
            v-model="siteUrl"
            placeholder="https://honeywell.atlassian.net"
            autocomplete="off"
            spellcheck="false"
          />
          <p class="form-desc">{{ t('honeywell.connection.siteUrlHint') }}</p>
        </div>

        <div class="hv-form__grid">
          <div class="form-item">
            <label class="form-label">{{ t('honeywell.connection.email') }}</label>
            <t-input
              v-model="email"
              placeholder="name@honeywell.com"
              autocomplete="off"
              spellcheck="false"
            />
            <p class="form-desc">{{ t('honeywell.connection.emailHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label required">{{ t('honeywell.connection.pat') }}</label>
            <t-input
              v-model="pat"
              type="password"
              :placeholder="t('honeywell.connection.patPlaceholder')"
              autocomplete="off"
            />
            <p class="form-desc">{{ t('honeywell.connection.patHint') }}</p>
          </div>
        </div>

        <div class="hv-actions">
          <t-button theme="primary" :loading="testing" :disabled="!canTest" @click="testConnection">
            {{ testing ? t('honeywell.connection.testing') : t('honeywell.connection.test') }}
          </t-button>
          <span v-if="testedAt" class="hv-actions__meta">
            {{ t('honeywell.connection.testedAt', { time: testedAt }) }}
          </span>
        </div>

        <div v-if="testState !== 'idle'" class="hv-checks">
          <div
            v-for="check in testChecks"
            :key="check.key"
            class="hv-check"
            :class="`is-${check.state}`"
          >
            <t-icon :name="checkIcon(check.state)" class="hv-check__icon" />
            <div class="hv-check__body">
              <span class="hv-check__name">{{ check.label }}</span>
              <span class="hv-check__detail">{{ check.detail }}</span>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- 2. What to ingest -->
    <section class="hv-card">
      <header class="hv-card__header">
        <div>
          <h3 class="hv-card__title">{{ t('honeywell.sync.title') }}</h3>
          <p class="hv-card__subtitle">{{ t('honeywell.sync.subtitle') }}</p>
        </div>
      </header>

      <div class="hv-form">
        <div class="form-item">
          <label class="form-label required">{{ t('honeywell.sync.targetKb') }}</label>
          <t-select
            v-model="selectedKbId"
            :placeholder="t('honeywell.sync.targetKbPlaceholder')"
            :loading="loadingKbs"
            filterable
          >
            <t-option
              v-for="kb in knowledgeBases"
              :key="kb.id"
              :value="kb.id"
              :label="kb.name"
            />
          </t-select>
          <p class="form-desc">{{ t('honeywell.sync.targetKbHint') }}</p>
        </div>

        <div class="hv-source-grid">
          <button
            v-for="card in sourceCards"
            :key="card.kind"
            type="button"
            class="hv-source-card"
            :disabled="!canOpenWizard"
            @click="openWizard(card.kind)"
          >
            <span class="hv-source-card__icon" aria-hidden="true">
              <t-icon :name="card.icon" size="18px" />
            </span>
            <span class="hv-source-card__body">
              <span class="hv-source-card__title">{{ card.title }}</span>
              <span class="hv-source-card__desc">{{ card.desc }}</span>
            </span>
            <t-icon name="chevron-right" class="hv-source-card__chevron" />
          </button>
        </div>
        <p v-if="!canOpenWizard" class="form-desc hv-hint">
          {{ t('honeywell.sync.prerequisite') }}
        </p>
      </div>
    </section>

    <!-- 3. Configured sources for the selected knowledge base -->
    <section class="hv-card">
      <header class="hv-card__header">
        <div>
          <h3 class="hv-card__title">{{ t('honeywell.sources.title') }}</h3>
          <p class="hv-card__subtitle">{{ t('honeywell.sources.subtitle') }}</p>
        </div>
        <t-button variant="text" size="small" :loading="loadingSources" @click="loadSources()">
          {{ t('common.refresh') }}
        </t-button>
      </header>

      <div v-if="runningCount > 0" class="hv-running-banner">
        <t-loading size="14px" />
        <span>{{ t('honeywell.sources.runningBanner', { count: runningCount }) }}</span>
      </div>

      <p v-if="!selectedKbId" class="hv-empty">{{ t('honeywell.sources.selectKb') }}</p>
      <t-loading v-else-if="loadingSources && !sources.length" size="small" />
      <p v-else-if="sources.length === 0" class="hv-empty">{{ t('honeywell.sources.empty') }}</p>
      <ul v-else class="hv-source-list">
        <li
          v-for="source in sources"
          :key="source.id"
          class="hv-source-row"
          :class="{ 'is-new': source.id === highlightedId, 'is-running': isRunning(source) }"
        >
          <div class="hv-source-row__main">
            <div class="hv-source-row__title">
              <span class="hv-source-row__name">{{ source.name }}</span>
              <t-tag size="small" variant="light">{{ connectorLabel(source.type) }}</t-tag>
              <t-tag size="small" variant="light">{{ contentKindLabel(source) }}</t-tag>
              <t-tag size="small" variant="light" :theme="statusTheme(source)">
                {{ statusLabel(source) }}
              </t-tag>
            </div>

            <!-- Live progress: the backend mirrors interim counters onto the
                 running sync log, so this stays informative during the ingest. -->
            <div v-if="isRunning(source)" class="hv-progress">
              <t-progress
                theme="line"
                :percentage="progressPercent(source)"
                :label="false"
                :stroke-width="4"
              />
              <span class="hv-progress__text">
                <template v-if="syncTotal(source) > 0">
                  {{ t('honeywell.sources.progress', { done: syncDone(source), total: syncTotal(source) }) }}
                  · {{ progressCounts(source) }}
                </template>
                <template v-else>{{ t('honeywell.sources.fetching') }}</template>
                · {{ elapsedText(source) }}
              </span>
            </div>

            <div v-else class="hv-source-row__meta">
              <span>{{ lastSyncText(source) }}</span>
              <span v-if="lastResultText(source)" class="hv-source-row__result">
                · {{ lastResultText(source) }}
              </span>
              <span v-if="source.error_message" class="hv-source-row__error" :title="source.error_message">
                · {{ source.error_message }}
              </span>
            </div>

            <p v-if="zeroMatchHint(source)" class="hv-zero-hint">
              {{ t('honeywell.sources.zeroMatch') }}
            </p>
          </div>
          <div class="hv-source-row__actions">
            <t-button
              size="small"
              variant="outline"
              :loading="syncingId === source.id || isRunning(source)"
              :disabled="isRunning(source)"
              @click="syncNow(source)"
            >
              {{ syncingId === source.id || isRunning(source)
                ? t('honeywell.sources.syncing')
                : t('honeywell.sources.syncNow') }}
            </t-button>
            <t-button size="small" variant="text" @click="editSource(source)">
              {{ t('honeywell.sources.edit') }}
            </t-button>
          </div>
        </li>
      </ul>
    </section>

    <DataSourceEditorDialog
      v-model:visible="dialogVisible"
      :kb-id="selectedKbId"
      :data-source="editingSource"
      :preset-type="preset.type"
      :preset-credentials="preset.credentials"
      :preset-settings="preset.settings"
      :preset-name="preset.name"
      @saved="onSaved"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { listKnowledgeBases } from '@/api/knowledge-base'
import {
  listDataSources,
  triggerSync,
  validateCredentials,
  type DataSource,
  type SyncLog,
} from '@/api/datasource'
import DataSourceEditorDialog from '@/views/knowledge/settings/DataSourceEditorDialog.vue'

type CheckState = 'idle' | 'running' | 'success' | 'error'
type SourceKind = 'confluence' | 'jira-requirement' | 'jira-defect'

const { t } = useI18n()

// Site + account are remembered locally (never the PAT): the token is only
// kept for this page's session and is persisted per data source by the
// backend, encrypted at rest.
const SITE_STORAGE_KEY = 'rdk.atlassian.site'
const EMAIL_STORAGE_KEY = 'rdk.atlassian.email'
const KB_STORAGE_KEY = 'rdk.atlassian.kb'

function readStored(key: string): string {
  try {
    return localStorage.getItem(key) || ''
  } catch {
    return ''
  }
}

function writeStored(key: string, value: string) {
  try {
    if (value) localStorage.setItem(key, value)
    else localStorage.removeItem(key)
  } catch {
    // localStorage may be unavailable in restricted contexts.
  }
}

const siteUrl = ref(readStored(SITE_STORAGE_KEY) || 'https://honeywell.atlassian.net')
const email = ref(readStored(EMAIL_STORAGE_KEY))
const pat = ref('')
const testing = ref(false)
const testedAt = ref('')
const testState = ref<CheckState>('idle')
const confluenceState = ref<CheckState>('idle')
const jiraState = ref<CheckState>('idle')
const confluenceDetail = ref('')
const jiraDetail = ref('')

const knowledgeBases = ref<Array<{ id: string; name: string }>>([])
const loadingKbs = ref(false)
const selectedKbId = ref(readStored(KB_STORAGE_KEY))
const sources = ref<DataSource[]>([])
const loadingSources = ref(false)
const syncingId = ref('')
const highlightedId = ref('')
const nowMs = ref(Date.now())

const dialogVisible = ref(false)
const editingSource = ref<DataSource | null>(null)
const preset = ref<{
  type?: string
  credentials?: Record<string, any>
  settings?: Record<string, any>
  name?: string
}>({})

const normalizedSite = computed(() => {
  const raw = siteUrl.value.trim().replace(/\/+$/, '')
  if (!raw) return ''
  return /^https?:\/\//i.test(raw) ? raw : `https://${raw}`
})

const canTest = computed(() => !!normalizedSite.value && !!pat.value.trim())
const canOpenWizard = computed(
  () => !!normalizedSite.value && !!pat.value.trim() && !!selectedKbId.value,
)

const testChecks = computed(() => [
  {
    key: 'confluence',
    label: t('honeywell.connection.confluenceLabel'),
    state: confluenceState.value,
    detail: confluenceDetail.value || t('honeywell.connection.checkPending'),
  },
  {
    key: 'jira',
    label: t('honeywell.connection.jiraLabel'),
    state: jiraState.value,
    detail: jiraDetail.value || t('honeywell.connection.checkPending'),
  },
])

const sourceCards = computed<Array<{
  kind: SourceKind
  icon: string
  title: string
  desc: string
}>>(() => [
  {
    kind: 'confluence',
    icon: 'file-search',
    title: t('honeywell.sync.confluence.title'),
    desc: t('honeywell.sync.confluence.desc'),
  },
  {
    kind: 'jira-requirement',
    icon: 'check-circle',
    title: t('honeywell.sync.requirement.title'),
    desc: t('honeywell.sync.requirement.desc'),
  },
  {
    kind: 'jira-defect',
    icon: 'error-circle',
    title: t('honeywell.sync.defect.title'),
    desc: t('honeywell.sync.defect.desc'),
  },
])

const runningCount = computed(() => sources.value.filter(isRunning).length)

function checkIcon(state: CheckState): string {
  if (state === 'success') return 'check-circle-filled'
  if (state === 'error') return 'error-circle-filled'
  if (state === 'running') return 'loading'
  return 'time'
}

function connectorLabel(type: string): string {
  return t(`datasource.connector.${type}`)
}

function contentKindLabel(source: DataSource): string {
  const kind = String(source.config?.settings?.content_kind || '')
  if (source.type === 'confluence') return t('honeywell.sources.kindConfluence')
  if (kind === 'defect') return t('honeywell.sources.kindDefect')
  if (kind === 'requirement') return t('honeywell.sources.kindRequirement')
  return t('honeywell.sources.kindAll')
}

function statusLabel(source: DataSource): string {
  if (isRunning(source)) return t('honeywell.sources.syncing')
  const status = source.status
  const key = `datasource.status.${status}`
  const label = t(key)
  return label === key ? status : label
}

function statusTheme(source: DataSource): 'success' | 'warning' | 'danger' | 'default' | 'primary' {
  if (isRunning(source)) return 'primary'
  if (source.status === 'active') return 'success'
  if (source.status === 'paused') return 'warning'
  if (source.status === 'error') return 'danger'
  return 'default'
}

function isRunning(source: DataSource): boolean {
  return source.latest_sync_log?.status === 'running'
}

function syncTotal(source: DataSource): number {
  return source.latest_sync_log?.items_total || 0
}

function syncDone(source: DataSource): number {
  const log = source.latest_sync_log
  if (!log) return 0
  return log.items_created + log.items_updated + log.items_deleted
    + log.items_skipped + log.items_failed
}

function progressPercent(source: DataSource): number {
  const total = syncTotal(source)
  if (total <= 0) return 0
  return Math.min(100, Math.round((syncDone(source) / total) * 100))
}

function progressCounts(source: DataSource): string {
  const log = source.latest_sync_log
  if (!log) return ''
  return t('honeywell.sources.progressCounts', {
    created: log.items_created,
    updated: log.items_updated,
    failed: log.items_failed,
  })
}

function elapsedText(source: DataSource): string {
  const startedAt = source.latest_sync_log?.started_at
  if (!startedAt) return ''
  const started = new Date(startedAt).getTime()
  if (Number.isNaN(started)) return ''
  const seconds = Math.max(0, Math.round((nowMs.value - started) / 1000))
  return t('honeywell.sources.elapsed', { seconds })
}

function lastSyncText(source: DataSource): string {
  if (!source.last_sync_at) return t('honeywell.sources.neverSynced')
  const time = new Date(source.last_sync_at)
  if (Number.isNaN(time.getTime())) return t('honeywell.sources.neverSynced')
  return t('honeywell.sources.lastSync', { time: time.toLocaleString() })
}

function lastResultText(source: DataSource): string {
  const log: SyncLog | undefined = source.latest_sync_log
  if (!log || log.status === 'running') return ''
  if (log.status === 'failed') {
    return log.error_message || t('honeywell.sources.lastFailed')
  }
  return t('honeywell.sources.lastResult', {
    created: log.items_created,
    updated: log.items_updated,
    failed: log.items_failed,
  })
}

function zeroMatchHint(source: DataSource): boolean {
  const log = source.latest_sync_log
  if (!log || log.status === 'running') return false
  if (log.status === 'failed') return false
  return (log.items_total || 0) === 0
}

async function loadKnowledgeBases() {
  loadingKbs.value = true
  try {
    const res: any = await listKnowledgeBases()
    const rows = Array.isArray(res) ? res : (Array.isArray(res?.data) ? res.data : [])
    knowledgeBases.value = rows.map((row: any) => ({ id: String(row.id), name: row.name }))
    // Keep the previously chosen target stable across visits: a shifted default
    // would make "已配置的同步源" look empty when it simply shows another KB.
    const stored = selectedKbId.value
    const stillExists = knowledgeBases.value.some(kb => kb.id === stored)
    if (!stored || !stillExists) {
      selectedKbId.value = knowledgeBases.value[0]?.id || ''
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('honeywell.loadKbFailed'))
  } finally {
    loadingKbs.value = false
  }
}

async function loadSources(silent = false) {
  if (!selectedKbId.value) {
    sources.value = []
    return
  }
  if (!silent) loadingSources.value = true
  try {
    const res: any = await listDataSources(selectedKbId.value)
    const rows: DataSource[] = Array.isArray(res) ? res : (Array.isArray(res?.data) ? res.data : [])
    sources.value = rows.filter(row => row.type === 'confluence' || row.type === 'jira')
    if (runningCount.value > 0) schedulePoll()
  } catch (e: any) {
    if (!silent) MessagePlugin.error(e?.message || t('honeywell.sources.loadFailed'))
  } finally {
    if (!silent) loadingSources.value = false
  }
}

// Poll while a sync runs so counters, status and "elapsed" keep moving without
// manual refresh. One timer at a time; it stops by itself when nothing runs.
let pollHandle: ReturnType<typeof setTimeout> | null = null
let clockHandle: ReturnType<typeof setInterval> | null = null
// A stale "running" log (crashed worker, lost ack) must not keep the page
// polling forever; cap the streak and let the user refresh by hand.
const MAX_POLLS = 240
let pollCount = 0

function schedulePoll(delay = 2500) {
  if (pollHandle) return
  if (pollCount >= MAX_POLLS) return
  pollHandle = setTimeout(async () => {
    pollHandle = null
    pollCount++
    await loadSources(true)
    if (runningCount.value > 0) schedulePoll()
    else pollCount = 0
  }, delay)
}

function stopPolling() {
  if (pollHandle) {
    clearTimeout(pollHandle)
    pollHandle = null
  }
}

function startClock() {
  if (clockHandle) return
  clockHandle = setInterval(() => {
    nowMs.value = Date.now()
    if (runningCount.value === 0) stopClock()
  }, 1000)
}

function stopClock() {
  if (clockHandle) {
    clearInterval(clockHandle)
    clockHandle = null
  }
}

watch(runningCount, (count) => {
  if (count > 0) {
    startClock()
    schedulePoll()
  } else {
    stopClock()
  }
})

// Cloud deployments authenticate with the account e-mail + API token
// (basic auth); Data Center deployments accept a bearer PAT.
function confluenceCredentials(): Record<string, any> {
  return {
    edition: 'cloud',
    base_url: normalizedSite.value,
    username: email.value.trim(),
    api_token: pat.value.trim(),
  }
}

function jiraCredentials(): Record<string, any> {
  return {
    base_url: normalizedSite.value,
    username: email.value.trim(),
    api_token: pat.value.trim(),
  }
}

async function testConnection() {
  if (!canTest.value) return
  testing.value = true
  testedAt.value = ''
  confluenceState.value = 'running'
  jiraState.value = 'running'
  confluenceDetail.value = ''
  jiraDetail.value = ''

  try {
    await validateCredentials('confluence', confluenceCredentials())
    confluenceState.value = 'success'
    confluenceDetail.value = t('honeywell.connection.checkSuccess')
  } catch (e: any) {
    confluenceState.value = 'error'
    confluenceDetail.value = e?.message || e?.error || t('honeywell.connection.checkFailed')
  }

  try {
    await validateCredentials('jira', jiraCredentials())
    jiraState.value = 'success'
    jiraDetail.value = t('honeywell.connection.checkSuccess')
  } catch (e: any) {
    jiraState.value = 'error'
    jiraDetail.value = e?.message || e?.error || t('honeywell.connection.checkFailed')
  }

  const ok = confluenceState.value === 'success' || jiraState.value === 'success'
  testState.value = ok ? 'success' : 'error'
  testedAt.value = new Date().toLocaleTimeString()
  writeStored(SITE_STORAGE_KEY, normalizedSite.value)
  writeStored(EMAIL_STORAGE_KEY, email.value.trim())
  testing.value = false

  if (ok) {
    MessagePlugin.success(t('honeywell.connection.partialSuccess'))
  } else {
    MessagePlugin.error(t('honeywell.connection.allFailed'))
  }
}

function openWizard(kind: SourceKind) {
  if (!canOpenWizard.value) return
  writeStored(SITE_STORAGE_KEY, normalizedSite.value)
  writeStored(EMAIL_STORAGE_KEY, email.value.trim())
  editingSource.value = null
  if (kind === 'confluence') {
    preset.value = {
      type: 'confluence',
      credentials: confluenceCredentials(),
      settings: {},
      name: t('honeywell.sync.confluence.defaultName'),
    }
  } else {
    preset.value = {
      type: 'jira',
      credentials: jiraCredentials(),
      settings: { content_kind: kind === 'jira-requirement' ? 'requirement' : 'defect' },
      name: kind === 'jira-requirement'
        ? t('honeywell.sync.requirement.defaultName')
        : t('honeywell.sync.defect.defaultName'),
    }
  }
  dialogVisible.value = true
}

function editSource(source: DataSource) {
  preset.value = {}
  editingSource.value = source
  dialogVisible.value = true
}

async function syncNow(source: DataSource) {
  syncingId.value = source.id
  try {
    await triggerSync(source.id)
    MessagePlugin.success(t('honeywell.sources.syncStarted'))
    await loadSources(true)
    startClock()
    pollCount = 0
    schedulePoll(1200)
  } catch (e: any) {
    MessagePlugin.error(e?.message || e?.error || t('honeywell.sources.syncFailed'))
  } finally {
    syncingId.value = ''
  }
}

async function onSaved() {
  const created = !editingSource.value
  editingSource.value = null
  await loadSources(true)
  if (created) {
    // Newest row is the one just saved; flag it briefly so the list change is
    // obvious instead of relying on the user noticing a new line.
    const newest = [...sources.value].sort(
      (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
    )[0]
    if (newest) {
      highlightedId.value = newest.id
      window.setTimeout(() => {
        if (highlightedId.value === newest.id) highlightedId.value = ''
      }, 8000)
    }
    MessagePlugin.success(t('honeywell.sources.saved'))
  }
  startClock()
  pollCount = 0
  schedulePoll(1200)
}

watch(selectedKbId, (kbId) => {
  writeStored(KB_STORAGE_KEY, kbId)
  void loadSources()
})


onMounted(async () => {
  await loadKnowledgeBases()
  await loadSources()
})

onBeforeUnmount(() => {
  stopPolling()
  stopClock()
})
</script>

<style scoped>
.honeywell-settings {
  padding: 4px 4px 24px;
}

.section-header {
  margin-bottom: 20px;
}

.section-header h2 {
  margin: 0 0 6px;
  font-size: var(--app-text-2xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.section-description {
  margin: 0;
  font-size: var(--app-text-md);
  line-height: 1.6;
  color: var(--td-text-color-secondary);
}

.hv-card {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  padding: 18px 20px;
  margin-bottom: 16px;
}

.hv-card__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

.hv-card__title {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.hv-card__subtitle {
  margin: 4px 0 0;
  font-size: var(--app-text-sm);
  line-height: 1.6;
  color: var(--td-text-color-secondary);
}

.hv-form__grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 12px;
}

.form-item {
  margin-bottom: 14px;
}

.form-label {
  display: block;
  margin-bottom: 6px;
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.form-label.required::after {
  content: ' *';
  color: var(--td-error-color);
}

.form-desc {
  margin: 6px 0 0;
  font-size: var(--app-text-sm);
  line-height: 1.6;
  color: var(--td-text-color-placeholder);
}

.hv-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 4px;
}

.hv-actions__meta {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.hv-link {
  flex-shrink: 0;
  font-size: var(--app-text-sm);
  color: var(--td-brand-color);
  text-decoration: none;
  white-space: nowrap;
}

.hv-link__icon {
  margin-left: 2px;
  font-size: var(--app-text-sm);
}

.hv-checks {
  margin-top: 14px;
  border-top: 1px dashed var(--td-component-stroke);
  padding-top: 12px;
  display: grid;
  gap: 8px;
}

.hv-check {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.hv-check__icon {
  margin-top: 1px;
  color: var(--td-text-color-placeholder);
}

.hv-check.is-success .hv-check__icon {
  color: var(--td-success-color);
}

.hv-check.is-error .hv-check__icon {
  color: var(--td-error-color);
}

.hv-check__name {
  font-weight: 500;
  color: var(--td-text-color-primary);
  margin-right: 6px;
}

.hv-check__detail {
  word-break: break-word;
}

.hv-source-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 12px;
}

.hv-source-card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  text-align: left;
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, box-shadow var(--app-motion-fast) ease;
}

.hv-source-card:hover:not(:disabled) {
  border-color: var(--td-brand-color);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04);
}

.hv-source-card:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}

.hv-source-card__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: var(--app-radius-md);
  background: var(--td-brand-color-light);
  color: var(--td-brand-color);
  flex-shrink: 0;
}

.hv-source-card__body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.hv-source-card__title {
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.hv-source-card__desc {
  font-size: var(--app-text-sm);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}

.hv-source-card__chevron {
  margin-left: auto;
  color: var(--td-text-color-placeholder);
}

.hv-hint {
  margin-top: 10px;
}

.hv-empty {
  margin: 4px 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.hv-running-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  margin-bottom: 12px;
  border-radius: var(--app-radius-md);
  background: var(--td-brand-color-light);
  color: var(--td-brand-color);
  font-size: var(--app-text-sm);
}

.hv-source-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 10px;
}

.hv-source-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  transition: border-color var(--app-motion-fast) ease;
}

.hv-source-row.is-running {
  border-color: var(--td-brand-color);
}

.hv-source-row.is-new {
  border-color: var(--td-success-color);
  box-shadow: 0 0 0 2px var(--td-success-color-light);
}

.hv-source-row__main {
  min-width: 0;
  flex: 1;
}

.hv-source-row__title {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.hv-source-row__name {
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.hv-source-row__meta {
  margin-top: 4px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.hv-source-row__result {
  color: var(--td-text-color-secondary);
}

.hv-source-row__error {
  color: var(--td-error-color);
}

.hv-progress {
  margin-top: 8px;
  max-width: 520px;
}

.hv-progress__text {
  display: block;
  margin-top: 4px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.hv-zero-hint {
  margin: 6px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-warning-color);
}

.hv-source-row__actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
</style>
