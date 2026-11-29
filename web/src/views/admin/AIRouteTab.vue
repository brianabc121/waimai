<script setup lang="ts">
// The pool's rules (docs/AI_RELAY_POOL_DESIGN.md §8.3): how a line is
// picked, what a failure does, who goes first when busy, turning keys off
// and back on, and which relays serve each model in use.
import './aiRelays'
import { computed, onMounted, reactive, ref } from 'vue'
import { get, put } from '../../api'
import { t } from '../../i18n'
import { featureName } from './aiUsage'
import { STRATEGIES } from './aiRelays'
import type { ModelLines, RouteView, Rules } from './aiRelays'

const view = ref<RouteView | null>(null), error = ref(''), busy = ref(false), saved = ref(false)
const f = reactive<Rules & { webhook: string; clear_webhook: boolean }>({ strategy: 'smart', sticky: true, max_switch: 3, rate_cool: 30, error_cool: 60,
  reserve: 20, busy_at: 80, merchant_share: 30, check_minutes: 10, mismatch: 20, webhook: '', clear_webhook: false })
function take(v: RouteView) { view.value = v; Object.assign(f, v.rules, { webhook: '', clear_webhook: false }) }
onMounted(async () => {
  try { take(await get<RouteView>('/admin/ai/route')) } catch (e) { error.value = (e as Error).message }
})
async function save() {
  busy.value = true; saved.value = false
  try { take(await put<RouteView>('/admin/ai/route', { ...f })); saved.value = true; error.value = '' } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
function clearHook() { f.clear_webhook = true; f.webhook = ''; void save() }

const uses = computed(() => {
  const by: Record<string, RouteView['features']> = { realtime: [], normal: [], background: [] }
  for (const x of view.value?.features ?? []) by[x.priority]?.push(x)
  return by
})
const useName = (f: string) => { const [feat, step] = f.split(':'); return featureName(feat) + (step ? ' · ' + t('ai.step.' + step) : '') }
const relays = computed(() => view.value?.relays ?? [])
const has = (m: ModelLines, id: number) => m.relays.includes(id)
const level = (m: ModelLines) => (m.lines === 0 ? 'bad' : new Set(m.relays).size === 1 ? 'warn' : 'ok')
const errorRows = computed(() => [
  ['rate', t('rp.r.err.rate_line', { s: f.rate_cool }), true], ['auth', t('rp.r.err.auth_line'), true],
  ['quota', t('rp.r.err.quota_line', { m: f.check_minutes }), true], ['over', t('rp.r.err.over_line'), true],
  ['nf', t('rp.r.err.nf_line'), true], ['server', t('rp.r.err.server_line', { s: f.error_cool }), true], ['bad', t('rp.r.err.bad_line'), false],
] as const)
</script>

<template>
  <div class="route" data-testid="rp-route">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="view">
      <div class="card">
        <div class="head"><h2>{{ t('rp.r.how') }}</h2></div>
        <div class="opts">
          <label v-for="s in STRATEGIES" :key="s" class="radio"><input v-model="f.strategy" type="radio" :value="s" :data-strategy="s" /> {{ t('rp.r.s.' + s) }}</label>
          <label class="radio"><input v-model="f.sticky" type="checkbox" data-testid="rp-sticky" /> {{ t('rp.r.sticky') }}</label>
        </div>
      </div>

      <div class="card flush">
        <div class="head"><h2>{{ t('rp.r.errors') }}</h2></div>
        <table class="data">
          <thead><tr><th>{{ t('rp.r.err.c') }}</th><th>{{ t('rp.r.err.line') }}</th><th>{{ t('rp.r.err.call') }}</th></tr></thead>
          <tbody>
            <tr v-for="[k, line, moves] in errorRows" :key="k"><td>{{ t('rp.r.err.' + k) }}</td><td :data-label="t('rp.r.err.line')">{{ line }}</td>
              <td :data-label="t('rp.r.err.call')"><span class="tag" :class="moves ? 'info' : ''">{{ t(moves ? 'rp.r.err.switch' : 'rp.r.err.same') }}</span></td></tr>
          </tbody>
        </table>
        <div class="nums">
          <label>{{ t('rp.r.max_switch') }}<input v-model.number="f.max_switch" type="number" min="0" max="10" data-testid="rp-max-switch" /></label>
          <label>{{ t('rp.r.rate_cool') }}<input v-model.number="f.rate_cool" type="number" min="1" max="3600" /></label>
          <label>{{ t('rp.r.error_cool') }}<input v-model.number="f.error_cool" type="number" min="1" max="3600" /></label>
        </div>
      </div>

      <div class="card">
        <div class="head"><h2>{{ t('rp.r.busy') }}</h2></div>
        <div class="nums">
          <label>{{ t('rp.r.reserve') }}<input v-model.number="f.reserve" type="number" min="0" max="90" /></label>
          <label>{{ t('rp.r.busy_at') }}<input v-model.number="f.busy_at" type="number" min="10" max="100" data-testid="rp-busy-at" /></label>
          <label>{{ t('rp.r.share') }}<input v-model.number="f.merchant_share" type="number" min="1" max="100" /></label>
        </div>
        <div class="small muted" style="margin-top:10px">{{ t('rp.r.uses') }}</div>
        <div class="prios">
          <div v-for="p in (['realtime', 'normal', 'background'] as const)" :key="p" class="prio" :data-prio="p">
            <div><b>{{ t('rp.r.prio.' + p) }}</b> <span class="small muted">{{ t('rp.r.prio_hint.' + p) }}</span></div>
            <div class="small">{{ uses[p].map(u => useName(u.feature) + (u.cacheable ? `（${t('rp.r.cacheable')}）` : '')).join('、') }}</div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="head"><h2>{{ t('rp.r.recover') }}</h2></div>
        <div class="nums">
          <label>{{ t('rp.r.check') }}<input v-model.number="f.check_minutes" type="number" min="1" max="1440" /></label>
          <label>{{ t('rp.r.mismatch') }}<input v-model.number="f.mismatch" type="number" min="1" max="100" /></label>
        </div>
        <label class="hook">{{ t('rp.r.webhook') }}
          <span class="row" style="gap:8px">
            <input v-model="f.webhook" spellcheck="false" :placeholder="view.webhook_set ? view.webhook : t('rp.r.webhook_ph')" data-testid="rp-webhook" />
            <button v-if="view.webhook_set" class="btn small danger" :disabled="busy" @click="clearHook">{{ t('rp.r.webhook_clear') }}</button>
          </span></label>
        <div class="small muted">{{ t('rp.r.webhook_hint') }}</div>
      </div>

      <div v-if="saved" class="banner ok" data-testid="rp-route-saved">{{ t('rp.r.saved') }}</div>
      <div class="row" style="justify-content:flex-end"><button class="btn primary" :disabled="busy" data-testid="rp-route-save" @click="save">{{ t('rp.r.save') }}</button></div>

      <div class="card flush">
        <div class="head"><h2>{{ t('rp.r.matrix') }}</h2><span class="small muted">{{ t('rp.r.matrix_hint') }}</span></div>
        <div class="scroll">
          <table class="data matrix" data-testid="rp-matrix">
            <thead><tr><th>{{ t('rp.r.m.model') }}</th><th v-for="r in relays" :key="r.id" class="c">{{ r.name }}<div class="small muted">{{ t('rp.tier.' + r.tier) }}</div></th>
              <th>{{ t('rp.r.m.lines') }}</th><th>{{ t('rp.r.m.uses') }}</th></tr></thead>
            <tbody>
              <tr v-for="m in view.models.items" :key="m.model" :class="level(m)" :data-model="m.model">
                <td class="mono">{{ m.model }}</td>
                <td v-for="r in relays" :key="r.id" class="c" :data-label="r.name">{{ has(m, r.id) ? '✓' : '' }}</td>
                <td :data-label="t('rp.r.m.lines')"><span class="tag" :class="level(m)">{{ m.lines === 0 ? t('rp.r.m.none') : level(m) === 'warn' ? t('rp.r.m.single') : t('rp.r.m.ok', { n: m.lines }) }}</span></td>
                <td class="small" :data-label="t('rp.r.m.uses')">{{ m.features.map(featureName).join('、') }}</td>
              </tr>
              <tr v-if="!view.models.items.length"><td :colspan="relays.length + 3" class="muted">{{ t('rp.r.m.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="view.models.open.length" class="small muted foot">{{ t('rp.r.m.open', { r: view.models.open.join('、') }) }}</div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.route { display: grid; gap: 14px; }
.opts { display: grid; gap: 8px; }
.radio { display: flex; gap: 8px; align-items: center; }
.radio input { width: auto; }
.nums { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; padding: 0; }
.card.flush .nums { padding: 12px 16px; }
.nums label, .hook { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
.hook { margin-top: 12px; }
.hook input { flex: 1; min-width: 0; }
.prios { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; margin-top: 6px; }
.prio { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; display: grid; gap: 4px; align-content: start; }
.scroll { overflow-x: auto; }
.matrix th.c, .matrix td.c { text-align: center; }
.matrix tr.bad td:first-child { color: var(--bad); }
.matrix tr.warn td:first-child { color: var(--warn); }
.foot { padding: 10px 16px; }
@media (max-width: 767px) {
  .nums, .prios { grid-template-columns: 1fr; }
  .matrix td.c { text-align: end; }
}
</style>
