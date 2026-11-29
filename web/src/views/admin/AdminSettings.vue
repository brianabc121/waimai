<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post, put } from '../../api'
import { t } from '../../i18n'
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
  active: { maps: string; routes: string; web_push: boolean; app_push: boolean; sms: string; translate: string; site?: string; vision?: string; rider_chat_hours?: number; rider_calls?: boolean }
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
const groups = ['maps', 'web_push', 'app_push', 'sms', 'translate', 'vision', 'site', 'rider_chat', 'rider_call'] as const
type Group = typeof groups[number]

function take(v: View) {
  view.value = v
  if (v.otp_sent_today != null) otpToday.value = v.otp_sent_today
  for (const s of v.items) draft[s.key] = s.secret ? '' : s.value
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
  try { take(await fn()); error.value = ''; failed.value = ''; saved.value = g } catch (e) {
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
  if (g === 'translate') return { on: a.translate !== 'off', text: t('ad.set.tr_' + a.translate) }
  if (g === 'vision') return { on: !!a.vision && a.vision !== 'off', text: a.vision && a.vision !== 'off' ? t('ad.set.vis_on', { m: a.vision }) : t('ad.set.off') }
  if (g === 'rider_call') return { on: !!a.rider_calls, text: t(a.rider_calls ? 'ad.set.on' : 'ad.set.off') }
  if (g === 'rider_chat') return { on: true, text: t('ad.set.rc_on', { h: a.rider_chat_hours ?? 3 }) }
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
const usd = (n: number) => '$' + n.toFixed(n < 1 ? 3 : 2)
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
            <select v-else-if="s.key === 'TRANSLATE_PROVIDER'" v-model="draft[s.key]" data-testid="tr-provider">
              <option value="">{{ t('ad.set.tr_auto') }}</option>
              <option v-for="p in ['claude-haiku-5-5', 'claude-sonnet-5-5', 'google', 'off']" :key="p" :value="p">{{ t('ad.set.tr_' + p) }}</option>
            </select>
            <select v-else-if="s.key === 'MENU_VISION_MODEL'" v-model="draft[s.key]" data-testid="vision-model">
              <option value="">{{ t('ad.set.vis_auto') }}</option>
              <option v-for="p in ['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5', 'off']" :key="p" :value="p">{{ t('ad.set.vis_' + p) }}</option>
            </select>
            <textarea v-else-if="s.key === 'FCM_SERVICE_ACCOUNT'" v-model="draft[s.key]" rows="3" spellcheck="false" :placeholder="t('ad.set.fcm_ph')"></textarea>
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
          <button class="btn primary" :disabled="busy || !dirty(g)" data-testid="save" @click="save(g)">{{ t('save') }}</button>
        </div>
      </div>
      <div class="small muted">{{ t('ad.set.not_here') }}</div>
    </template>
  </div>
</template>

<style scoped>
.gcheck { margin-top: 10px; padding: 10px 12px; border: 1px solid var(--edge, #ddd); border-radius: 8px; display: grid; gap: 6px; }
.gc-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
</style>
