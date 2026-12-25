<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post, put } from '../../api'
import { has, t } from '../../i18n'
import { checkGoogle, type GoogleCheck } from '../../maps'
import { fmtDateTime } from './util'

// Keys of outside services. A secret never comes back from the server: the
// page shows a masked hint and an empty box that replaces it when filled in.
interface Setting {
  key: string; group: string; secret: boolean; source: 'admin' | 'env' | 'none'
  value: string; unreadable: boolean; updated_at: string | null; updated_by: string
}
interface View {
  items: Setting[]
  active: { maps: string; routes: string; web_push: boolean; app_push: boolean; sms: string; translate: string; site?: string; vision?: string; vision_pdf?: boolean; rider_chat_hours?: number; rider_calls?: boolean; indexing?: boolean; track17?: string; mail?: boolean; fx?: string
    ai?: { source: '' | 'pool' | 'relay' | 'anthropic'; protocol: string; url: string; plain: boolean; relays: number; lines: number } }
  otp_sent_today?: number
  weak_secret: boolean
}

const view = ref<View | null>(null)
const otpToday = ref<number | null>(null)
const draft = reactive<Record<string, string>>({})
const error = ref('')
const failed = ref('') // the group whose save was refused
const saved = ref('')
const busy = ref(false)
const groups = ['maps', 'web_push', 'app_push', 'sms', 'mail', 'ai', 'translate', 'vision', 'parcel_track', 'fx', 'site', 'rider_chat', 'rider_call', 'turnstile', 'seo'] as const
type Group = typeof groups[number]

// g: the group just saved. Only its boxes go back to what is saved; a box of
// another group written and not saved stays (review 5b80f72 F07a-4)
function take(v: View, g?: Group) {
  const old = Object.fromEntries((view.value?.items ?? []).map(s => [s.key, s]))
  view.value = v
  if (v.otp_sent_today != null) otpToday.value = v.otp_sent_today
  for (const s of v.items) {
    const was = old[s.key], d = draft[s.key] ?? ''
    const written = g !== undefined && s.group !== g && !!was && (was.secret ? d !== '' : d !== was.value)
    if (!written) draft[s.key] = s.secret ? '' : s.value
  }
}
onMounted(async () => {
  try { take(await get<View>('/admin/settings')) } catch (e) { error.value = (e as Error).message }
})

const byKey = computed(() => Object.fromEntries((view.value?.items ?? []).map(s => [s.key, s])))
// the SMS boxes follow the provider picked in the form, before it is saved
function shown(g: Group): Setting[] {
  const all = (view.value?.items ?? []).filter(s => s.group === g)
  if (g !== 'sms') return all
  const p = draft.SMS_PROVIDER || 'log'
  return all.filter(s => s.key === 'SMS_PROVIDER' || (p === 'webhook' && s.key.startsWith('SMS_WEBHOOK')) || (p === 'twilio' && s.key.startsWith('TWILIO')))
}
// what the form changes: a filled-in secret, or another value of a plain field
function changes(g: Group): Record<string, string> {
  const out: Record<string, string> = {}
  for (const s of shown(g)) {
    const v = (draft[s.key] ?? '').trim()
    if (s.secret ? v !== '' : v !== s.value) out[s.key] = v
  }
  return out
}
const dirty = (g: Group) => Object.keys(changes(g)).length > 0

async function send(g: Group, fn: () => Promise<View>) {
  if (busy.value) return
  busy.value = true
  saved.value = ''
  try { take(await fn(), g); error.value = ''; failed.value = ''; saved.value = g } catch (e) {
    const refused = e instanceof ApiError && (e.code === 'SETTINGS_INCOMPLETE' || e.code === 'VALIDATION')
    error.value = (refused ? t('ad.set.refused') : '') + (e as Error).message
    failed.value = g
  }
  busy.value = false
}
const save = (g: Group) => send(g, () => put<View>('/admin/settings', { values: changes(g) }))
function clear(s: Setting) {
  if (!confirm(t('ad.set.clear_confirm', { name: t('ad.set.k.' + s.key) }))) return
  void send(s.group as Group, () => put<View>('/admin/settings', { values: { [s.key]: '' } }))
}
function newPair() {
  if (view.value?.active.web_push && !confirm(t('ad.set.vapid_confirm'))) return
  void send('web_push', () => post<View>('/admin/settings/vapid'))
}

// "Check" asks Google, from this browser and with the key now in use, for each
// service the address features need. Places is the one usually left off, and
// without it a typed place name comes back as a bare street.
const gcheck = ref<GoogleCheck | null>(null), checking = ref(false)
async function runCheck() {
  checking.value = true; gcheck.value = null
  const key = await get<{ maps_key: string }>('/config').then(c => c.maps_key || '', () => '')
  gcheck.value = await checkGoogle(key).catch((e): GoogleCheck => ({ maps: false, geocoding: false, places: false, error: String(e?.message ?? e) }))
  checking.value = false
}

function state(g: Group): { on: boolean; text: string } {
  const a = view.value!.active
  if (g === 'maps') return { on: a.maps !== 'off', text: t('ad.set.maps_' + a.maps) + ' · ' + t('ad.set.routes_' + a.routes) }
  if (g === 'web_push') return { on: a.web_push, text: t(a.web_push ? 'ad.set.on' : 'ad.set.off') }
  if (g === 'app_push') return { on: a.app_push, text: t(a.app_push ? 'ad.set.on' : 'ad.set.off') }
  if (g === 'ai') {
    const ai = a.ai
    if (!ai?.source) return { on: false, text: t('ad.set.off') }
    if (ai.source === 'pool') return { on: ai.lines > 0, text: t('ad.set.ai_pool', { r: ai.relays, n: ai.lines }) }
    if (ai.source === 'anthropic') return { on: true, text: t('ad.set.ai_anthropic') }
    return { on: true, text: t('ad.set.ai_relay', { h: hostOf(ai.url), p: t('ad.set.p_' + ai.protocol) }) }
  }
  if (g === 'translate') return { on: a.translate !== 'off', text: has('ad.set.tr_' + a.translate) ? t('ad.set.tr_' + a.translate) : a.translate }
  if (g === 'mail') return { on: !!a.mail, text: t(a.mail ? 'ad.set.on' : 'ad.set.mail_off') }
  if (g === 'parcel_track') return { on: !!a.track17 && a.track17 !== 'off', text: t(a.track17 === 'stub' ? 'ad.set.track_stub' : a.track17 === 'on' ? 'ad.set.on' : 'ad.set.off') }
  if (g === 'fx') return { on: a.fx !== 'stub', text: t('ad.set.fx_' + (a.fx || 'frankfurter')) }
  if (g === 'vision') return { on: !!a.vision && a.vision !== 'off', text: a.vision && a.vision !== 'off' ? t('ad.set.vis_on', { m: a.vision }) : t('ad.set.off') }
  if (g === 'rider_call') return { on: !!a.rider_calls, text: t(a.rider_calls ? 'ad.set.on' : 'ad.set.off') }
  if (g === 'rider_chat') return { on: true, text: t('ad.set.rc_on', { h: a.rider_chat_hours ?? 3 }) }
  if (g === 'seo') return { on: !!a.indexing, text: t(a.indexing ? 'ad.set.on' : 'ad.set.off') }
  if (g === 'site') return { on: !!a.site, text: a.site ? t('ad.set.site_on', { d: a.site }) : t('ad.set.off') }
  return { on: a.sms !== 'log', text: t('ad.set.sms_' + a.sms) }
}

// Reading pictures of price lists: what it cost lately, and a try-out with a
// built-in sample picture.
interface VisionUsage { enabled: boolean; model: string; price_check: boolean; daily_limit: number; images: number; cost_usd: number
  days: { day: string; images: number; cached: number; failed: number; items: number; input_tokens: number; output_tokens: number; cost_usd: number }[]
  stores: { branch_id: number; name: string; images: number; cost_usd: number }[] }
interface VisionTest { ok: boolean; error: string; model: string; millis: number; items: string[]; input_tokens: number; output_tokens: number; cost_usd: number; price_check: string }
const usage = ref<VisionUsage | null>(null)
const vtest = ref<VisionTest | null>(null), vtesting = ref(false), vtestErr = ref('')
const loadUsage = () => get<VisionUsage>('/admin/vision/usage').then(u => { usage.value = u }, () => {})
onMounted(loadUsage)
async function tryVision() {
  vtesting.value = true; vtest.value = null; vtestErr.value = ''
  try { vtest.value = await post<VisionTest>('/admin/vision/test') } catch (e) { vtestErr.value = (e as Error).message }
  vtesting.value = false
  void loadUsage()
}
const usd = (n: number) => '$' + n.toFixed(n === 0 ? 0 : n < 0.01 ? 4 : n < 1 ? 3 : 2)
const hostOf = (u: string) => { try { return new URL(u).host } catch { return u } }

// The two model boxes offer the usual Claude models, or any name the relay
// knows, typed in.
const presets: Record<string, string[]> = {
  MENU_VISION_MODEL: ['', 'claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5', 'off'],
  TRANSLATE_PROVIDER: ['', 'claude-haiku-5-5', 'claude-sonnet-5-5', 'google', 'off'],
}
const typing = reactive<Record<string, boolean>>({})
const typed = (k: string) => !!typing[k] || !presets[k].includes(draft[k] ?? '')
function choose(k: string, v: string) {
  if (v === '__custom') {
    if (presets[k].includes(draft[k] ?? '')) draft[k] = ''
    typing[k] = true
  } else { draft[k] = v; typing[k] = false }
}

// The model service: a one-line question to see that address, key and model
// work, and the models the relay offers.
interface AITest { ok: boolean; error: string; error_code: string; http_status: number; source: string; protocol: string; url: string
  model: string; served_model: string; reply: string; response_id: string; request_id: string; millis: number
  input_tokens: number; output_tokens: number; cost_usd: number | null; relay_name?: string; key_hint?: string }
const aiModel = ref(''), aiTest = ref<AITest | null>(null), aiBusy = ref(''), aiErr = ref('')
const aiModels = ref<string[] | null>(null)
const aiErrText = (code: string) => has('ad.set.ai_err.' + code) ? t('ad.set.ai_err.' + code) : ''
async function testAI() {
  aiBusy.value = 'test'; aiTest.value = null; aiErr.value = ''
  try { aiTest.value = await post<AITest>('/admin/ai/test', { model: aiModel.value.trim() }) } catch (e) { aiErr.value = (e as Error).message }
  aiBusy.value = ''
}
async function listAI() {
  aiBusy.value = 'models'; aiModels.value = null; aiErr.value = ''
  try { aiModels.value = (await get<{ models: string[] }>('/admin/ai/models')).models } catch (e) {
    const code = e instanceof ApiError ? e.details?.code ?? '' : ''
    aiErr.value = [aiErrText(code), (e as Error).message].filter(Boolean).join(' · ')
  }
  aiBusy.value = ''
}
function useModel(m: string) {
  aiModel.value = m
  draft.MENU_VISION_MODEL = m
  typing.MENU_VISION_MODEL = !presets.MENU_VISION_MODEL.includes(m)
}
</script>

<template>
  <div class="adm-page adm-set">
    <div class="banner info">{{ t('ad.set.intro') }}</div>
    <div v-if="view?.weak_secret" class="banner warn" data-testid="weak-secret">{{ t('ad.set.weak_secret') }}</div>
    <div v-if="error && !failed" class="banner bad">{{ error }}</div>
    <template v-if="view">
      <div v-for="g in groups" :key="g" class="card" :data-group="g">
        <div class="head">
          <div><h2>{{ t('ad.set.g.' + g) }}</h2><div class="small muted">{{ t('ad.set.g.' + g + '_hint') }}</div></div>
          <span class="tag" :class="state(g).on ? 'ok' : ''" data-testid="state">{{ state(g).text }}</span>
        </div>
        <div v-if="g === 'sms' && otpToday != null" class="small muted" data-testid="otp-today" style="margin-bottom:8px">{{ t('ad.set.otp_today', { n: otpToday }) }}</div>
        <div v-if="failed === g" class="banner bad" data-testid="set-error">{{ error }}</div>
        <div v-if="saved === g" class="banner ok" data-testid="set-saved">{{ t('ad.set.saved') }}</div>
        <div v-for="s in shown(g)" :key="s.key" class="set-row" :data-key="s.key">
          <div class="set-name">
            <div><b>{{ t('ad.set.k.' + s.key) }}</b></div>
            <div class="mono muted">{{ s.key }}</div>
          </div>
          <div class="set-now">
            <span v-if="s.unreadable" class="tag bad">{{ t('ad.set.unreadable') }}</span>
            <span v-else class="tag" :class="{ ok: s.source === 'admin', info: s.source === 'env' }" data-testid="source">{{ t('ad.set.src_' + s.source) }}</span>
            <span v-if="s.secret && s.value" class="mono" data-testid="mask">{{ s.value }}</span>
            <div v-if="s.source === 'admin' && s.updated_at" class="small muted">{{ t('ad.set.updated', { who: s.updated_by || '—', at: fmtDateTime(s.updated_at) }) }}</div>
          </div>
          <div class="set-edit">
            <select v-if="s.key === 'SMS_PROVIDER'" v-model="draft[s.key]">
              <option value="log">{{ t('ad.set.sms_log') }}</option>
              <option value="webhook">{{ t('ad.set.sms_webhook') }}</option>
              <option value="twilio">{{ t('ad.set.sms_twilio') }}</option>
            </select>
            <div v-else-if="presets[s.key]" class="model-pick">
              <select :value="typed(s.key) ? '__custom' : draft[s.key]" :data-testid="s.key === 'MENU_VISION_MODEL' ? 'vision-model' : 'tr-provider'"
                @change="choose(s.key, ($event.target as HTMLSelectElement).value)">
                <option v-for="p in presets[s.key]" :key="p" :value="p">{{ t((s.key === 'MENU_VISION_MODEL' ? 'ad.set.vis_' : 'ad.set.tr_') + (p || 'auto')) }}</option>
                <option value="__custom">{{ t('ad.set.model_custom') }}</option>
              </select>
              <input v-if="typed(s.key)" v-model="draft[s.key]" spellcheck="false" :placeholder="t('ad.set.model_ph')" :data-testid="'custom-' + s.key" />
            </div>
            <textarea v-else-if="s.key === 'FCM_SERVICE_ACCOUNT' || s.key === 'GOOGLE_INDEXING_ACCOUNT'" v-model="draft[s.key]" rows="3" spellcheck="false" :placeholder="t(s.key === 'FCM_SERVICE_ACCOUNT' ? 'ad.set.fcm_ph' : 'ad.set.indexing_ph')"></textarea>
            <input v-else v-model="draft[s.key]" :type="s.secret ? 'password' : 'text'" autocomplete="new-password" spellcheck="false"
              :placeholder="s.secret ? t(s.source === 'none' ? 'ad.set.enter' : 'ad.set.replace') : s.key === 'STORE_SITE_DOMAIN' ? 'abcfood.com' : s.key === 'RIDER_CHAT_HOURS' ? '3' : s.key === 'LIVEKIT_URL' ? 'wss://call.example.com' : ''" />
            <button v-if="s.source === 'admin' || s.unreadable" class="btn small danger" :disabled="busy" data-testid="clear" @click="clear(s)">{{ t('ad.set.clear') }}</button>
          </div>
        </div>
        <div v-if="g === 'maps' && gcheck" class="gcheck" data-testid="g-check">
          <div v-if="gcheck.error === 'none' || gcheck.error === 'stub'" class="small muted">{{ t('ad.set.check_' + gcheck.error) }}</div>
          <template v-else>
            <div v-for="k in (['maps', 'geocoding', 'places'] as const)" :key="k" class="gc-row" :data-svc="k" :data-ok="gcheck[k]">
              <span class="tag" :class="gcheck[k] ? 'ok' : 'bad'">{{ gcheck[k] ? '✓' : '✕' }}</span>
              <b>{{ t('ad.set.check_' + k) }}</b>
              <span class="small muted">{{ t('ad.set.check_' + k + (gcheck[k] ? '_ok' : '_bad')) }}</span>
            </div>
            <div v-if="gcheck.error" class="small muted mono">{{ gcheck.error }}</div>
            <div class="small muted">{{ t('ad.set.check_note') }}</div>
          </template>
        </div>
        <div v-if="g === 'ai'" class="gcheck" data-testid="ai-panel">
          <router-link to="/admin/ai-relays" data-testid="ai-relays-link"><b>{{ t('ad.set.ai_pool_link') }}</b></router-link>
          <div v-if="view.active.ai?.source === 'relay' || view.active.ai?.source === 'anthropic'" class="small muted" data-testid="ai-env">{{ t('ad.set.ai_env_note') }}</div>
          <div v-if="view.active.ai?.url" class="small">{{ t('ad.set.ai_url') }}<span class="mono" data-testid="ai-url">{{ view.active.ai.url }}</span></div>
          <div v-if="view.active.ai?.plain" class="banner warn small">{{ t('ad.set.ai_plain') }}</div>
          <div v-if="view.active.ai?.protocol === 'openai'" class="small muted">{{ t('ad.set.ai_pdf') }}</div>
          <div class="small muted">{{ t('ad.set.ai_note') }}</div>
          <div class="row ai-try">
            <input v-model="aiModel" spellcheck="false" :placeholder="t('ad.set.ai_model_ph')" data-testid="ai-model" />
            <button class="btn" :disabled="!!aiBusy || !view.active.ai?.source" data-testid="ai-test" @click="testAI">{{ aiBusy === 'test' ? t('ad.set.checking') : t('ad.set.ai_test') }}</button>
            <button class="btn" :disabled="!!aiBusy || !view.active.ai?.source" data-testid="ai-models" @click="listAI">{{ aiBusy === 'models' ? t('ad.set.checking') : t('ad.set.ai_models') }}</button>
            <router-link to="/admin/ai-usage" class="small" data-testid="ai-usage-link">{{ t('ad.set.ai_usage') }}</router-link>
          </div>
          <div v-if="aiErr" class="banner bad" data-testid="ai-error">{{ aiErr }}</div>
          <div v-if="aiTest" class="banner" :class="aiTest.ok ? 'ok' : 'bad'" data-testid="ai-test-result">
            <b>{{ t(aiTest.ok ? 'ad.set.ai_test_ok' : 'ad.set.ai_test_bad') }}</b>
            {{ aiTest.model }} · {{ (aiTest.millis / 1000).toFixed(1) }}s<template v-if="aiTest.relay_name"> · <span data-testid="ai-test-line">{{ aiTest.relay_name }} · …{{ aiTest.key_hint }}</span></template>
            <template v-if="aiTest.ok"> · {{ t('ad.set.ai_reply', { r: aiTest.reply }) }} · {{ t('ad.set.ai_tokens', { i: aiTest.input_tokens, o: aiTest.output_tokens }) }}<template v-if="aiTest.cost_usd != null"> · {{ usd(aiTest.cost_usd) }}</template></template>
            <div v-if="aiTest.error_code" class="small"><b>{{ aiErrText(aiTest.error_code) }}</b><span v-if="aiTest.http_status"> · HTTP {{ aiTest.http_status }}</span><span v-if="aiTest.error"> · {{ aiTest.error }}</span></div>
            <div v-if="aiTest.served_model && aiTest.served_model !== aiTest.model" class="small">{{ t('ad.set.ai_served', { m: aiTest.served_model }) }}</div>
            <div v-if="aiTest.request_id" class="small mono">{{ t('ad.set.ai_req', { r: aiTest.request_id }) }}</div>
          </div>
          <div v-if="aiModels" data-testid="ai-model-list">
            <div class="small">{{ aiModels.length ? t('ad.set.ai_models_n', { n: aiModels.length }) : t('ad.set.ai_models_none') }}</div>
            <div class="chips">
              <button v-for="m in aiModels" :key="m" class="chip mono" :class="{ on: draft.MENU_VISION_MODEL === m }" @click="useModel(m)">{{ m }}</button>
            </div>
          </div>
        </div>
        <div v-if="g === 'vision'" class="gcheck" data-testid="vision-usage">
          <div class="small muted">{{ t('ad.set.vis_note') }}</div>
          <template v-if="usage">
            <div><b>{{ t('ad.set.vis_30', { n: usage.images, cost: usd(usage.cost_usd) }) }}</b> · {{ t('ad.set.vis_limit', { n: usage.daily_limit }) }} · {{ t(usage.price_check ? 'ad.set.vis_check_on' : 'ad.set.vis_check_off') }}</div>
            <table v-if="usage.days.length" class="data small">
              <thead><tr><th>{{ t('ad.set.vis_day') }}</th><th class="right">{{ t('ad.set.vis_images') }}</th><th class="right">{{ t('ad.set.vis_failed') }}</th><th class="right">{{ t('ad.set.vis_items') }}</th><th class="right">{{ t('ad.set.vis_cost') }}</th></tr></thead>
              <tbody><tr v-for="d in usage.days.slice(0, 7)" :key="d.day"><td>{{ d.day }}</td><td class="right">{{ d.images }}</td><td class="right">{{ d.failed }}</td><td class="right">{{ d.items }}</td><td class="right">{{ usd(d.cost_usd) }}</td></tr></tbody>
            </table>
            <div v-if="usage.stores.length" class="small">{{ t('ad.set.vis_top') }}{{ usage.stores.slice(0, 5).map(x => `${x.name} ${x.images}`).join('、') }}</div>
          </template>
          <div v-if="vtestErr" class="banner bad">{{ vtestErr }}</div>
          <div v-if="vtest" class="banner" :class="vtest.ok ? 'ok' : 'bad'" data-testid="vision-test-result">
            <b>{{ t(vtest.ok ? 'ad.set.vis_test_ok' : 'ad.set.vis_test_bad') }}</b> {{ vtest.model }} · {{ (vtest.millis / 1000).toFixed(1) }}s · {{ usd(vtest.cost_usd) }}<span v-if="vtest.error"> · {{ vtest.error }}</span>
            <span v-if="vtest.price_check"> · {{ t('ad.set.vis_check_' + vtest.price_check) }}</span>
            <div v-for="(x, i) in vtest.items" :key="i" class="small mono">{{ x }}</div>
          </div>
        </div>
        <div class="row" style="justify-content:flex-end;margin-top:12px">
          <button v-if="g === 'vision'" class="btn" :disabled="vtesting || !view.active.vision || view.active.vision === 'off'" data-testid="vision-test" @click="tryVision">{{ vtesting ? t('ad.set.checking') : t('ad.set.vis_test') }}</button>
          <button v-if="g === 'maps'" class="btn" :disabled="checking" data-testid="g-check-run" @click="runCheck">{{ checking ? t('ad.set.checking') : t('ad.set.check') }}</button>
          <button v-if="g === 'web_push'" class="btn" :disabled="busy" data-testid="new-pair" @click="newPair">{{ t('ad.set.new_pair') }}</button>
          <button v-if="shown(g).length" class="btn primary" :disabled="busy || !dirty(g)" data-testid="save" @click="save(g)">{{ t('save') }}</button>
        </div>
      </div>
      <div class="small muted">{{ t('ad.set.not_here') }}</div>
    </template>
  </div>
</template>

<style scoped>
.gcheck { margin-top: 10px; padding: 10px 12px; border: 1px solid var(--edge, #ddd); border-radius: 8px; display: grid; gap: 6px; }
.gc-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.model-pick { display: grid; gap: 6px; flex: 1; min-width: 0; }
.ai-try { gap: 8px; flex-wrap: wrap; align-items: center; }
.ai-try input { flex: 1 1 200px; min-width: 0; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; max-height: 180px; overflow: auto; }
.chip { border: 1px solid var(--edge, #ddd); background: transparent; border-radius: 999px; padding: 3px 10px; font-size: 12px; cursor: pointer; }
.chip.on { border-color: var(--brand, #2563eb); color: var(--brand, #2563eb); }
</style>
