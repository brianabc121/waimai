<script setup lang="ts">
// Model relays (docs/AI_RELAY_POOL_DESIGN.md §8): the relays and their keys
// as they stand now, by tier, with what each key did this minute and today;
// the routing rules; the line record.
import './aiRelays'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { fmtDateTime, fmtTime, ms } from './util'
import { featureName, tokens, usd } from './aiUsage'
import { keyStatus, limitText, pctOf, statusTone } from './aiRelays'
import type { Pool, PoolAlert, Relay, RelayKey, RelayTest } from './aiRelays'
import { monitor, poll } from './monitor'
import AIRelayEditor from './AIRelayEditor.vue'
import AIKeyDrawer from './AIKeyDrawer.vue'
import AIRouteTab from './AIRouteTab.vue'
import AIEventsTab from './AIEventsTab.vue'

const route = useRoute(), router = useRouter()
const tabs = ['pool', 'route', 'events'] as const
type Tab = typeof tabs[number]
const tab = ref<Tab>((tabs as readonly string[]).includes(String(route.query.tab)) ? route.query.tab as Tab : 'pool')
function pick(x: Tab) { tab.value = x; void router.replace({ query: x === 'pool' ? {} : { tab: x } }) }

const pool = ref<Pool | null>(null), error = ref(''), loadedAt = ref(Date.now()), now = ref(Date.now())
const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
function take(p: Pool) {
  pool.value = p
  loadedAt.value = Date.now()
  monitor.aiProblems = p.alerts.filter(a => a.kind === 'disabled' || a.kind === 'no_line').length
}
async function load() {
  try { take(await get<Pool>('/admin/ai/relays?tz=' + encodeURIComponent(tz))); error.value = '' } catch (e) { error.value = (e as Error).message }
}
let stop = () => {}, clock = 0
onMounted(() => {
  stop = poll(() => { if (tab.value === 'pool' && !editing.value && !keyOpen.value) return load() }, 10)
  clock = window.setInterval(() => { now.value = Date.now() }, 1000)
})
onUnmounted(() => { stop(); window.clearInterval(clock) })

// a resting key's seconds left, counted down between two loads
const left = (k: RelayKey) => Math.max(0, k.cool_left - Math.floor((now.value - loadedAt.value) / 1000))
const statusOf = (k: RelayKey) => (k.status === 'cooling' && left(k) === 0 ? 'probe' : k.status)
const statusText = (k: RelayKey) => (statusOf(k) === 'cooling' ? keyStatus({ ...k, cool_left: left(k) }) : keyStatus({ ...k, status: statusOf(k) }))

const only = ref<'all' | 'problems'>('all')
const troubled = (r: Relay) => !r.enabled || (r.mismatch != null && r.mismatch > (pool.value?.rules.mismatch ?? 20)) || r.keys.some(k => k.status !== 'ok' && k.status !== 'probe') || !r.keys.length
const tiers = computed(() => [1, 2, 3].map(tier => ({
  tier, relays: (pool.value?.relays ?? []).filter(r => r.tier === tier && (only.value === 'all' || troubled(r))),
})).filter(g => g.relays.length))
function tierHint(tier: number, relays: Relay[]) {
  if (tier !== 1) return t('rpl.tier_hint.' + tier)
  return t('rpl.tier_hint.1', { w: relays.filter(r => r.enabled).map(r => `${r.name} ${r.weight}`).join(' · ') })
}
const initial = (r: Relay) => (r.kind === 'anthropic' ? 'A' : [...r.name.replace(/^(中转站|relay)\s*/i, '')][0]?.toUpperCase() || 'R')
const hostPath = (u: string) => u.replace(/^https?:\/\//, '')
const modelsText = (r: Relay) => r.models_mode === 'list' ? t('rpl.models_list', { n: r.models.length })
  : r.fetched_models.length ? t('rpl.models_all_n', { n: r.fetched_models.length }) : t('rpl.models_all')
const cap = (v: boolean | null) => (v == null ? '?' : v ? '✓' : '×')
const tested = (r: Relay) => (!r.tested_at ? t('rpl.untested') : t(r.test_ok ? 'rpl.tested_ok' : 'rpl.tested_bad', { at: fmtDateTime(r.tested_at) }))

function alertText(a: PoolAlert): string {
  switch (a.kind) {
    case 'disabled': return t('rpl.al.disabled.' + (a.state === 'quota' ? 'quota' : 'auth'), { r: a.relay ?? '', h: a.hint ?? '', m: pool.value?.rules.check_minutes ?? 10 })
    case 'unreadable': return t('rpl.al.unreadable', { r: a.relay ?? '', h: a.hint ?? '' })
    case 'no_line': return t('rpl.al.no_line', { m: a.model ?? '', f: (a.features ?? []).map(featureName).join('、') })
    case 'busy': return t('rpl.al.busy', { p: a.pct ?? 80 })
    case 'mismatch': return t('rpl.al.mismatch', { r: a.relay ?? '', p: a.pct ?? 0 })
  }
  const s = pool.value!.summary
  return (s.headroom != null ? t('rpl.al.suggest', { peak: tokens(s.peak_tokens), limit: tokens(s.peak_limit), h: s.headroom }) : t('rpl.al.suggest_limited')) + t('rpl.al.add_key')
}
const tone = (a: PoolAlert) => (a.kind === 'disabled' || a.kind === 'unreadable' || a.kind === 'no_line' ? 'bad' : 'warn')

// changes
const busy = ref('')
async function act(what: string, fn: () => Promise<Pool>) {
  if (busy.value) return
  busy.value = what
  try { take(await fn()); error.value = '' } catch (e) { error.value = (e as Error).message }
  busy.value = ''
}
const relayInput = (r: Relay, change: Partial<Relay> = {}) => {
  const x = { ...r, ...change }
  return { name: x.name, kind: x.kind, protocol: x.protocol, base_url: x.base_url, tier: x.tier, weight: x.weight, models_mode: x.models_mode,
    models: x.models, model_map: x.model_map, price_ratio: x.price_ratio, enabled: x.enabled, note: x.note,
    // the server writes these from the body too: paused and back, they stay (review 5b80f72 F07a-1)
    web_model: x.web_model ?? '', web_only: !!x.web_only, chat_ok: !!x.chat_ok }
}
const toggle = (r: Relay) => act('toggle' + r.id, () => put<Pool>(`/admin/ai/relays/${r.id}`, relayInput(r, { enabled: !r.enabled })))
function remove(r: Relay) {
  if (!confirm(t('rpl.delete_confirm', { n: r.name }))) return
  void act('del' + r.id, () => del<Pool>(`/admin/ai/relays/${r.id}`))
}
const enableKey = (id: number) => act('enable' + id, () => post<Pool>(`/admin/ai/relay-keys/${id}/enable`))

// the test of a relay, or of all of them
const tests = ref<{ relay: Relay; res?: RelayTest; err?: string }[] | null>(null)
async function test(list: Relay[]) {
  if (busy.value || !list.length) return
  busy.value = 'test'
  tests.value = list.map(relay => ({ relay }))
  for (const x of tests.value) {
    try { x.res = await post<RelayTest>(`/admin/ai/relays/${x.relay.id}/test`, {}); take(x.res.pool) } catch (e) { x.err = (e as Error).message }
    tests.value = [...tests.value]
  }
  busy.value = ''
}

// the editor and a key's details
const editing = ref<Relay | 'new' | null>(null)
const keyOpen = ref(0)
const openKey = (id: number) => { keyOpen.value = id }
const onSaved = (p: Pool) => { take(p) }
</script>

<template>
  <div class="adm-page ai-relays">
    <div class="banner info">{{ t('rpl.intro') }}
      <a href="#" @click.prevent="pick('route')">{{ t('rpl.tab.route') }} →</a>
      <a href="#" @click.prevent="pick('events')">{{ t('rpl.tab.events') }} →</a>
      <router-link to="/admin/ai-usage">{{ t('rpl.to_usage') }}</router-link>
    </div>
    <div class="tabs" role="tablist">
      <button v-for="x in tabs" :key="x" :class="{ on: tab === x }" role="tab" :data-tab="x" @click="pick(x)">{{ t('rpl.tab.' + x) }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="rp-error">{{ error }}</div>

    <template v-if="tab === 'pool' && pool">
      <div v-for="(a, i) in pool.alerts" :key="i" class="banner row wrap rp-alert" :class="tone(a)" :data-alert="a.kind">
        <span class="grow">{{ alertText(a) }}</span>
        <button v-if="a.kind === 'disabled' && a.key_id" class="btn small" :disabled="!!busy" data-testid="rp-alert-enable" @click="enableKey(a.key_id!)">{{ t('rpl.al.enable') }}</button>
        <button v-if="a.key_id" class="btn small" @click="openKey(a.key_id!)">{{ t('rpl.al.see') }}</button>
      </div>
      <div v-if="pool.env && !pool.relays.length" class="banner warn" data-testid="rp-env">{{ t('rpl.env', { src: t('rpl.env_' + pool.env.source), url: pool.env.url }) }}</div>

      <div class="adm-grid5 stat">
        <div class="card"><div class="muted small">{{ t('rpl.k.lines') }}</div><div class="v" data-testid="rp-lines">{{ t('rpl.k.lines_n', { n: pool.summary.lines }) }}</div>
          <div class="small muted">{{ t('rpl.k.lines_sub', { ok: pool.summary.ok, c: pool.summary.cooling, off: pool.summary.off }) }}</div></div>
        <div class="card"><div class="muted small">{{ t('rpl.k.minute') }}</div>
          <template v-if="pool.summary.minute_limit">
            <div class="v">{{ pool.summary.busy_pct }}%</div>
            <div class="small num">{{ tokens(pool.summary.minute_tokens) }} / {{ tokens(pool.summary.minute_limit) }}</div>
            <div class="bar"><i :style="{ width: Math.min(100, pool.summary.busy_pct) + '%' }" :class="{ full: pool.summary.busy_pct >= pool.rules.busy_at }"></i></div>
            <div class="small muted">{{ t('rpl.k.minute_sub') }}</div>
          </template>
          <template v-else><div class="v">{{ tokens(pool.summary.minute_tokens) }}</div><div class="small muted">{{ t('rpl.k.minute_none') }}</div></template></div>
        <div class="card"><div class="muted small">{{ t('rpl.k.calls') }}</div><div class="v" data-testid="rp-calls">{{ pool.summary.calls.toLocaleString('en-US') }}</div>
          <div class="small" :class="pool.summary.failed ? 'bad-text' : 'muted'">{{ t('rpl.k.calls_sub', { f: pool.summary.failed }) }}</div></div>
        <div class="card"><div class="muted small">{{ t('rpl.k.switched') }}</div><div class="v" data-testid="rp-switched">{{ t('rpl.k.switched_n', { n: pool.summary.switched }) }}</div>
          <div class="small muted">{{ t('rpl.k.switched_sub') }}</div></div>
        <div class="card"><div class="muted small">{{ t('rpl.k.cost') }}</div><div class="v">{{ usd(pool.summary.cost_usd) }}</div>
          <div class="small muted">{{ t('rpl.k.cost_sub') }}</div></div>
      </div>

      <div class="row wrap rp-bar">
        <div class="tabs"><button :class="{ on: only === 'all' }" @click="only = 'all'">{{ t('rpl.filter.all') }}</button>
          <button :class="{ on: only === 'problems' }" data-testid="rp-problems" @click="only = 'problems'">{{ t('rpl.filter.problems') }}</button></div>
        <span class="small muted grow rp-note">{{ t('rpl.tier_note') }}</span>
        <button class="btn" :disabled="!!busy || !pool.relays.length" data-testid="rp-test-all" @click="test(pool.relays.filter(r => r.enabled))">{{ busy === 'test' ? t('rpl.testing') : t('rpl.test_all') }}</button>
        <button class="btn primary" data-testid="rp-add" @click="editing = 'new'">{{ t('rpl.add') }}</button>
      </div>

      <div v-if="!pool.relays.length" class="card muted" data-testid="rp-empty">{{ t('rpl.empty') }}</div>
      <section v-for="g in tiers" :key="g.tier" class="tier" :data-tier="g.tier">
        <div class="tier-head"><b>{{ t('rpl.tier.' + g.tier) }}</b><span class="small muted">{{ tierHint(g.tier, g.relays) }}</span></div>
        <div v-for="r in g.relays" :key="r.id" class="card flush relay" :class="{ dim: !r.enabled }" :data-relay="r.name">
          <div class="rhead">
            <div class="avatar" :class="{ off: !r.enabled }">{{ initial(r) }}</div>
            <div class="grow rinfo">
              <div class="row wrap rtitle"><b>{{ r.name }}</b>
                <span class="tag">{{ r.kind === 'anthropic' ? t('rpl.kind.anthropic') : t('ad.set.p_' + r.protocol) }}</span>
                <span v-if="!r.enabled" class="tag" data-testid="rp-relay-off">{{ t('rpl.off_tag') }}</span>
                <span v-if="r.mismatch != null && r.mismatch > pool.rules.mismatch" class="tag warn">{{ t('rpl.mismatch', { p: r.mismatch }) }}</span>
                <span v-if="r.web_model" class="tag" :class="r.web_ok === false ? 'warn' : 'info'" :title="r.web_ok === false ? t('rpl.web.bad') : ''" data-testid="rp-web-tag">{{ t('rpl.web.tag', { m: r.web_model }) }}</span>
                <span v-if="r.web_only" class="tag">{{ t('rpl.web.only') }}</span>
                <span v-if="r.chat_ok" class="tag info" data-testid="rp-chat-tag">{{ t('rpl.chat.tag') }}</span>
              </div>
              <div class="rmeta small muted">
                <span class="mono">{{ hostPath(r.base_url) }}</span><span>{{ t('rpl.weight', { n: r.weight }) }}</span><span>{{ t('rpl.ratio', { n: r.price_ratio }) }}</span>
                <span :title="(r.models_mode === 'list' ? r.models : r.fetched_models).join('\n')">{{ modelsText(r) }}</span>
                <span>{{ t('rpl.cap.pdf') }} {{ cap(r.can_pdf) }} · {{ t('rpl.cap.batch') }} {{ cap(r.can_batch) }}</span>
                <span :class="{ 'bad-text': r.tested_at && !r.test_ok }">{{ tested(r) }}</span>
              </div>
              <div v-if="r.plain" class="small warn-text">{{ t('ad.set.ai_plain') }}</div>
            </div>
            <div class="row racts">
              <button class="btn small" :disabled="!!busy" data-testid="rp-test" @click="test([r])">{{ t('rpl.test') }}</button>
              <button class="btn small" data-testid="rp-edit" @click="editing = r">{{ t('rpl.edit') }}</button>
              <button class="btn small" :disabled="!!busy" data-testid="rp-toggle" @click="toggle(r)">{{ r.enabled ? t('rpl.turn_off') : t('rpl.turn_on') }}</button>
              <button class="btn small danger" :disabled="!!busy" data-testid="rp-delete" @click="remove(r)">{{ t('rpl.delete') }}</button>
            </div>
          </div>
          <table v-if="r.keys.length" class="data keys">
            <thead><tr><th>{{ t('rpl.c.key') }}</th><th>{{ t('rpl.c.status') }}</th><th>{{ t('rpl.c.min_req') }}</th><th>{{ t('rpl.c.min_tok') }}</th>
              <th class="right">{{ t('rpl.c.today') }}</th><th class="right">{{ t('rpl.c.millis') }}</th><th class="right">{{ t('rpl.c.cache') }}</th><th class="right">{{ t('rpl.c.cost') }}</th></tr></thead>
            <tbody>
              <tr v-for="k in r.keys" :key="k.id" class="click" :class="{ dim: statusOf(k) !== 'ok' && statusOf(k) !== 'cooling' && statusOf(k) !== 'probe' }"
                :data-key="k.hint" :data-status="statusOf(k)" @click="openKey(k.id)">
                <td :data-label="t('rpl.c.key')"><span class="mono">…{{ k.hint }}</span> <span v-if="k.note" class="small muted">{{ k.note }}</span></td>
                <td :data-label="t('rpl.c.status')">
                  <span class="tag" :class="statusTone(statusOf(k))" data-testid="rp-key-status">{{ statusText(k) }}</span>
                  <div v-if="statusOf(k) === 'cooling' && k.cool_reason" class="small muted">{{ k.cool_until ? fmtTime(k.cool_until) + ' · ' : '' }}{{ k.cool_reason }}</div>
                  <div v-else-if="(k.status === 'quota' || k.status === 'auth') && k.state_at" class="small muted">{{ fmtTime(k.state_at) }}<template v-if="k.status === 'quota' && k.next_check_at"> · {{ t('rpl.st.next_check', { at: fmtTime(k.next_check_at) }) }}</template></div>
                </td>
                <td :data-label="t('rpl.c.min_req')">
                  <div class="row between small num"><span><b>{{ limitText(k.minute_requests, k.limit_rpm, false) }}</b></span>
                    <span class="muted">{{ k.limit_rpm ? (pctOf(k.minute_requests, k.limit_rpm) >= 100 ? '100% ' + t('rpl.full') : pctOf(k.minute_requests, k.limit_rpm) + '%') : t('rpl.no_limit') }}</span></div>
                  <div class="bar"><i :style="{ width: pctOf(k.minute_requests, k.limit_rpm) + '%' }" :class="{ full: pctOf(k.minute_requests, k.limit_rpm) >= 90 }"></i></div>
                </td>
                <td :data-label="t('rpl.c.min_tok')">
                  <div class="row between small num"><span><b>{{ limitText(k.minute_tokens, k.limit_tpm, true) }}</b></span>
                    <span class="muted">{{ !k.limit_tpm ? t('rpl.no_limit') : !k.tpm && k.learned_tpm ? t('rpl.told', { n: tokens(k.learned_tpm) }) : pctOf(k.minute_tokens, k.limit_tpm) + '%' }}</span></div>
                  <div class="bar"><i :style="{ width: pctOf(k.minute_tokens, k.limit_tpm) + '%' }" :class="{ full: pctOf(k.minute_tokens, k.limit_tpm) >= 90 }"></i></div>
                </td>
                <td class="right num" :data-label="t('rpl.c.today')">{{ k.calls.toLocaleString('en-US') }} / <span :class="{ 'bad-text': k.failed }">{{ k.failed }}</span></td>
                <td class="right num" :data-label="t('rpl.c.millis')">{{ k.millis ? ms(k.millis) : '—' }}</td>
                <td class="right num" :data-label="t('rpl.c.cache')">{{ k.cache_hit != null ? k.cache_hit + '%' : '—' }}</td>
                <td class="right num" :data-label="t('rpl.c.cost')">{{ usd(k.cost_usd) }}</td>
              </tr>
            </tbody>
          </table>
          <div v-else class="small muted nokeys">{{ t('rpl.no_keys') }}</div>
        </div>
      </section>
    </template>

    <AIRouteTab v-if="tab === 'route'" />
    <AIEventsTab v-if="tab === 'events'" :relays="pool?.relays ?? []" @open-key="openKey" />

    <AIRelayEditor v-if="editing" :relay="editing === 'new' ? null : editing" @close="editing = null" @saved="onSaved" />
    <AIKeyDrawer v-if="keyOpen" :key-id="keyOpen" @close="keyOpen = 0; load()" @changed="onSaved" />

    <div v-if="tests" class="sheet-mask" @click.self="!busy && (tests = null)">
      <div class="sheet rp-sheet" role="dialog" aria-modal="true" data-testid="rp-test-result">
        <div class="sheet-head row"><b class="grow">{{ tests.length === 1 ? t('rpl.t.title', { n: tests[0].relay.name }) : t('rpl.test_all') }}</b>
          <button class="btn small" :disabled="busy === 'test'" @click="tests = null">{{ t('rpl.t.close') }}</button></div>
        <div class="sheet-body">
          <div v-for="x in tests" :key="x.relay.id" class="rtest" :data-tested="x.relay.name">
            <h3 v-if="tests.length > 1">{{ x.relay.name }}</h3>
            <div v-if="!x.res && !x.err" class="muted small">{{ t('rpl.testing') }}</div>
            <div v-if="x.err" class="banner bad">{{ x.err }}</div>
            <template v-if="x.res">
              <div class="small muted">{{ t('rpl.t.with', { m: x.res.tested_with }) }}</div>
              <div v-for="k in x.res.keys" :key="k.key_id" class="banner" :class="k.ok ? 'ok' : 'bad'" :data-test-key="k.key_hint">
                <b>…{{ k.key_hint }} · {{ t(k.ok ? 'rpl.t.ok' : 'rpl.t.bad') }}</b> · {{ (k.millis / 1000).toFixed(1) }}s
                <template v-if="k.ok"> · {{ t('ad.set.ai_reply', { r: k.reply }) }}<template v-if="k.served_model && k.served_model !== k.model"> · {{ t('ad.set.ai_served', { m: k.served_model }) }}</template></template>
                <div v-if="!k.ok" class="small"><b>{{ t('ad.set.ai_err.' + k.error_code) }}</b><span v-if="k.http_status"> · HTTP {{ k.http_status }}</span><span v-if="k.error"> · {{ k.error }}</span></div>
                <div v-if="k.request_id" class="small mono">{{ t('ad.set.ai_req', { r: k.request_id }) }}</div>
              </div>
              <div class="small"><b>{{ t('rpl.t.caps') }}</b>：{{ t('rpl.cap.pdf') }} {{ x.res.can_pdf == null ? t('rpl.t.unknown') : t(x.res.can_pdf ? 'rpl.t.yes' : 'rpl.t.no') }}
                · {{ t('rpl.cap.batch') }} {{ x.res.can_batch == null ? t('rpl.t.unknown') : t(x.res.can_batch ? 'rpl.t.yes' : 'rpl.t.no') }}</div>
              <div v-if="x.res.web" class="small" :class="x.res.web === 'ok' ? '' : 'warn-text'" data-testid="rp-test-web"><b>{{ t('rpl.t.web') }}</b>：{{ x.res.web === 'ok' ? t('rpl.t.web_ok') : x.res.web === 'none' ? t('rpl.t.web_none') : x.res.web }}</div>
              <div v-if="x.res.models_error" class="small muted">{{ t('rpl.t.models_err', { e: x.res.models_error }) }}</div>
              <details v-else-if="x.res.models.length" class="small"><summary>{{ t('rpl.t.models', { n: x.res.models.length }) }}</summary>
                <div class="chips"><span v-for="m in x.res.models" :key="m" class="chip mono">{{ m }}</span></div></details>
            </template>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ai-relays .banner a { margin-inline-start: 10px; white-space: nowrap; }
.rp-alert { gap: 8px; align-items: center; }
.rp-bar { gap: 10px; align-items: center; }
.rp-note { flex: 1 1 240px; min-width: 0; }
.bad-text { color: var(--bad); } .warn-text { color: var(--warn); }
.bar { height: 5px; background: #e3ebf6; border-radius: 3px; overflow: hidden; margin-top: 4px; }
.bar i { display: block; height: 100%; background: #2a78d6; border-radius: 3px; }
.bar i.full { background: var(--bad); }
.tier { display: grid; gap: 12px; }
.tier-head { display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; }
.tier-head b { font-size: 16px; }
.relay.dim { opacity: .7; }
.rhead { display: flex; gap: 12px; padding: 14px 16px; align-items: flex-start; border-bottom: 1px solid var(--line); }
.avatar { width: 38px; height: 38px; border-radius: 8px; background: #23272e; color: #fff; display: grid; place-items: center; font-weight: 700; flex: none; }
.avatar.off { background: #9aa1ab; }
.rinfo { min-width: 0; display: grid; gap: 4px; }
.rtitle { gap: 8px; align-items: center; } .rtitle b { font-size: 16px; }
.rmeta { display: flex; flex-wrap: wrap; gap: 4px 16px; }
.rmeta .mono { word-break: break-all; }
.racts { gap: 6px; flex-wrap: wrap; justify-content: flex-end; }
table.keys td { vertical-align: top; }
table.keys td:nth-child(3), table.keys td:nth-child(4) { min-width: 170px; }
table.keys tr.dim td { color: var(--muted); }
.nokeys { padding: 12px 16px; }
.num { font-variant-numeric: tabular-nums; }
.rp-sheet { max-width: 720px !important; }
.rtest { display: grid; gap: 6px; margin-bottom: 12px; }
.rtest h3 { font-size: 14px; margin: 6px 0 0; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; max-height: 180px; overflow: auto; }
.chip { border: 1px solid var(--line); border-radius: 999px; padding: 2px 9px; font-size: 12px; }
@media (max-width: 767px) {
  .rhead { flex-wrap: wrap; }
  .racts { width: 100%; justify-content: flex-start; }
  .rp-note { order: 9; flex-basis: 100%; }
  table.keys td:nth-child(3), table.keys td:nth-child(4) { min-width: 0; }
  table.keys td[data-label]:nth-child(3), table.keys td[data-label]:nth-child(4) { text-align: start; }
}
</style>
