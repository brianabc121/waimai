<script setup lang="ts">
// One key of a relay (docs/AI_RELAY_POOL_DESIGN.md §8.5): its last 60
// minutes against its limits, today, its record, and its settings: limits,
// turning it off or back on, putting a new key in its place.
import './aiRelays'
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import Chart from './charts/Chart.vue'
import type { ChartSeries } from './charts/Chart.vue'
import { count, fmtDateTime, ms } from './util'
import { tokens, usd } from './aiUsage'
import { eventDetail, keyStatus, statusTone } from './aiRelays'
import type { KeyDetail, Pool } from './aiRelays'

const props = defineProps<{ keyId: number }>()
const emit = defineEmits<{ close: []; changed: [pool: Pool] }>()
const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
const d = ref<KeyDetail | null>(null), error = ref(''), busy = ref(false), saved = ref(false)
const f = reactive({ note: '', rpm: '', tpm: '', daily: '', inflight: '', enabled: true, key: '' })
async function load() {
  try {
    d.value = await get<KeyDetail>(`/admin/ai/relay-keys/${props.keyId}/minutes?tz=${encodeURIComponent(tz)}`)
    const k = d.value.key
    Object.assign(f, { note: k.note, rpm: k.rpm ?? '', tpm: k.tpm ?? '', daily: k.daily_usd ?? '', inflight: k.max_inflight ?? '', enabled: k.enabled, key: '' })
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

const times = computed(() => (d.value?.minutes ?? []).map(m => m.at))
const reqSeries = computed<ChartSeries[]>(() => [
  { key: 'ok', label: t('rpl.d.req'), color: '#2a78d6', values: (d.value?.minutes ?? []).map(m => m.requests - m.failed) },
  { key: 'failed', label: t('rpl.d.failed'), color: '#d03b2b', values: (d.value?.minutes ?? []).map(m => m.failed) },
])
const tokSeries = computed<ChartSeries[]>(() => [{ key: 'tok', label: t('rpl.d.tok'), color: '#f47230', values: (d.value?.minutes ?? []).map(m => m.tokens) }])

const num = (s: string | number) => { const n = Number(String(s).trim()); return String(s).trim() === '' || !Number.isFinite(n) ? null : n }
async function run(fn: () => Promise<Pool>, close = false) {
  busy.value = true; saved.value = false
  try {
    emit('changed', await fn())
    if (close) { emit('close'); return }
    await load()
    saved.value = true
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const save = () => run(() => put<Pool>(`/admin/ai/relay-keys/${props.keyId}`, { note: f.note, rpm: num(f.rpm), tpm: num(f.tpm),
  daily_usd: num(f.daily), max_inflight: num(f.inflight), enabled: f.enabled, key: f.key.trim() }))
const enable = () => run(() => post<Pool>(`/admin/ai/relay-keys/${props.keyId}/enable`))
function remove() {
  if (!d.value || !confirm(t('rpl.d.delete_confirm', { h: d.value.key.hint }))) return
  void run(() => del<Pool>(`/admin/ai/relay-keys/${props.keyId}`), true)
}
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !busy.value) emit('close') }
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="sheet-mask side" @click.self="!busy && emit('close')">
    <div class="sheet side" role="dialog" aria-modal="true" data-testid="rp-key">
      <div class="sheet-head row">
        <b class="grow">{{ d ? t('rpl.d.title', { h: d.key.hint, r: d.relay }) : '…' }}</b>
        <span v-if="d" class="tag" :class="statusTone(d.key.status)">{{ keyStatus(d.key) }}</span>
        <button class="btn small" :disabled="busy" @click="emit('close')">{{ t('rpl.t.close') }}</button>
      </div>
      <div class="sheet-body kd">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <template v-if="d">
          <div v-if="d.key.state_reason && d.key.status !== 'ok'" class="banner bad small">{{ d.key.state_reason }}</div>
          <div class="small" data-testid="rp-key-today">{{ t('rpl.d.today', { c: count(d.key.calls), f: d.key.failed, ms: d.key.millis ? ms(d.key.millis) : '—',
            h: d.key.cache_hit != null ? d.key.cache_hit + '%' : '—', cost: usd(d.key.cost_usd) }) }}</div>
          <div v-if="d.key.learned_rpm || d.key.learned_tpm" class="small muted">{{ t('rpl.d.learned', { rpm: d.key.learned_rpm ?? '—', tpm: d.key.learned_tpm ? tokens(d.key.learned_tpm) : '—' }) }}</div>
          <h3>{{ t('rpl.d.hour') }} · {{ t('rpl.d.req') }}<span v-if="d.key.limit_rpm" class="small muted"> · {{ t('rpl.d.limit_rpm', { n: d.key.limit_rpm }) }}</span></h3>
          <Chart kind="bars" :times="times" :step-seconds="60" :series="reqSeries" :format="count" :label="t('rpl.d.req')" :height="140" :min-max="d.key.limit_rpm || 5" />
          <h3>{{ t('rpl.d.tok') }}<span v-if="d.key.limit_tpm" class="small muted"> · {{ t('rpl.d.limit_tpm', { n: tokens(d.key.limit_tpm) }) }}</span></h3>
          <Chart kind="bars" :times="times" :step-seconds="60" :series="tokSeries" :format="tokens" :label="t('rpl.d.tok')" :height="140" :min-max="d.key.limit_tpm || 1000" />

          <h3>{{ t('rpl.d.settings') }}</h3>
          <div class="form">
            <label>{{ t('rpl.e.note') }}<input v-model="f.note" maxlength="100" /></label>
            <div class="grid4">
              <label class="small">{{ t('rpl.e.rpm') }}<input v-model="f.rpm" inputmode="numeric" :placeholder="t('rpl.e.limit_ph')" data-testid="rp-key-rpm" /></label>
              <label class="small">{{ t('rpl.e.tpm') }}<input v-model="f.tpm" inputmode="numeric" :placeholder="t('rpl.e.limit_ph')" /></label>
              <label class="small">{{ t('rpl.e.daily') }}<input v-model="f.daily" inputmode="decimal" /></label>
              <label class="small">{{ t('rpl.e.inflight') }}<input v-model="f.inflight" inputmode="numeric" /></label>
            </div>
            <label>{{ t('rpl.d.new_key') }}<input v-model="f.key" type="password" autocomplete="new-password" spellcheck="false" :placeholder="t('rpl.d.new_key_ph')" data-testid="rp-new-key" /></label>
            <label class="radio"><input v-model="f.enabled" type="checkbox" data-testid="rp-key-enabled" /> {{ t('rpl.d.enabled') }}</label>
            <div v-if="saved" class="banner ok small">{{ t('rpl.e.saved') }}</div>
            <div class="row wrap acts">
              <button class="btn primary" :disabled="busy" data-testid="rp-key-save" @click="save">{{ t('rpl.e.save') }}</button>
              <button v-if="['auth', 'quota', 'off', 'cooling', 'probe'].includes(d.key.status)" class="btn" :disabled="busy" data-testid="rp-key-enable" @click="enable">{{ t('rpl.al.enable') }}</button>
              <router-link class="btn link" :to="`/admin/ai-usage?relay_id=${d.relay_id}&key_id=${d.key.id}`">{{ t('rpl.d.calls') }}</router-link>
              <span class="grow"></span>
              <button class="btn danger" :disabled="busy" data-testid="rp-key-delete" @click="remove">{{ t('rpl.delete') }}</button>
            </div>
          </div>

          <h3>{{ t('rpl.d.events') }}</h3>
          <table class="data small" data-testid="rp-key-events">
            <tbody>
              <tr v-for="e in d.events" :key="e.id" :data-kind="e.kind">
                <td class="num nowrap">{{ fmtDateTime(e.at) }}</td>
                <td><span class="tag" :class="e.kind === 'disabled' || e.kind === 'probe_fail' ? 'bad' : e.kind === 'cool' ? 'info' : e.kind === 'recovered' || e.kind === 'probe_ok' ? 'ok' : ''">{{ t('rpl.ev.' + e.kind) }}</span></td>
                <td>{{ eventDetail(e) }}<span v-if="e.model" class="mono muted"> · {{ e.model }}</span><span v-if="e.actor_name" class="muted"> · {{ e.actor_name }}</span></td>
                <td><router-link v-if="e.call_id" :to="`/admin/ai-usage?call=${e.call_id}`">#{{ e.call_id }}</router-link></td>
              </tr>
              <tr v-if="!d.events.length"><td class="muted">{{ t('rpl.ev.none') }}</td></tr>
            </tbody>
          </table>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.kd { display: grid; gap: 8px; align-content: start; }
.kd h3 { font-size: 14px; margin: 10px 0 0; }
.form { display: grid; gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
.form label.small { font-weight: 500; font-size: 12px; }
.form label.radio { display: flex; gap: 6px; align-items: center; font-weight: 500; }
.form label.radio input { width: auto; }
.grid4 { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.acts { gap: 8px; align-items: center; }
.nowrap { white-space: nowrap; }
@media (max-width: 640px) { .grid4 { grid-template-columns: 1fr 1fr; } }
</style>
