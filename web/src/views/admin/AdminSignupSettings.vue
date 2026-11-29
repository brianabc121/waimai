<script setup lang="ts">
// Self sign-up settings and the opening funnel (docs/MERCHANT_SIGNUP_DESIGN.md
// §8.6, §9.4): the switch, how stores open, where they may, the limits of
// a new store, and how far the stores of the last 30 days got.
import { computed, onMounted, ref } from 'vue'
import { get, put } from '../../api'
import { COMMON, CODES, countryName } from '../../dial'
import { locale, t } from '../../i18n'
import type { SignupFunnel, SignupSettings } from './types'
import { count, fmtDateTime } from './util'

const emit = defineEmits<{ saved: [SignupSettings] }>()
const f = ref<SignupSettings | null>(null), brands = ref(''), funnel = ref<SignupFunnel | null>(null)
const error = ref(''), saved = ref(false), saving = ref(false)

function take(s: SignupSettings) { f.value = s; brands.value = s.brands.join('\n') }
onMounted(async () => {
  try {
    const [s, fn] = await Promise.all([get<SignupSettings>('/admin/signup-settings'), get<SignupFunnel>('/admin/signup-funnel')])
    take(s); funnel.value = fn
  } catch (e) { error.value = (e as Error).message }
})

async function save() {
  if (!f.value || saving.value) return
  saving.value = true; error.value = ''; saved.value = false
  try {
    const body = { ...f.value, brands: brands.value.split(/[\n,，、]/).map(b => b.trim()).filter(Boolean) }
    const s = await put<SignupSettings>('/admin/signup-settings', body)
    take(s); saved.value = true; emit('saved', s)
  } catch (e) { error.value = (e as Error).message } finally { saving.value = false }
}

// ---- countries ----
const name = (cc: string) => countryName(cc, locale.value)
const choices = computed(() => {
  const rest = Object.keys(CODES).filter(c => !COMMON.includes(c)).sort((a, b) => name(a).localeCompare(name(b)))
  return [...COMMON, ...rest].filter(c => !f.value?.countries.includes(c))
})
function addCountry(e: Event) {
  const el = e.target as HTMLSelectElement
  if (el.value && f.value && !f.value.countries.includes(el.value)) f.value.countries = [...f.value.countries, el.value]
  el.value = ''
}
function dropCountry(cc: string) { if (f.value) f.value.countries = f.value.countries.filter(c => c !== cc) }

// ---- the funnel ----
const first = computed(() => funnel.value?.steps[0]?.count ?? 0)
const share = (n: number) => (first.value ? Math.round((n / first.value) * 100) : 0)
const lost = computed(() => {
  const s = funnel.value?.steps ?? [], i = s.findIndex(x => x.key === funnel.value?.worst)
  return i > 0 ? s[i - 1].count - s[i].count : 0
})
</script>

<template>
  <div class="nss" data-testid="signup-settings">
    <p class="small muted" style="margin:0">{{ t('nsa.intro.settings') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="nss-grid">
      <form v-if="f" class="card nss-form" @submit.prevent="save">
        <div class="nss-row">
          <div><b>{{ t('nsa.s.enabled') }}</b><div class="small muted">{{ t('nsa.s.enabled_hint') }}</div></div>
          <div class="nss-v"><button type="button" class="sw" :class="{ on: f.enabled }" role="switch" :aria-checked="f.enabled" data-testid="nss-enabled"
            @click="f.enabled = !f.enabled"></button> {{ t(f.enabled ? 'nsa.s.on' : 'nsa.s.off') }}
            <input v-if="!f.enabled" v-model="f.contact" maxlength="200" :placeholder="t('nsa.s.contact_ph')" :aria-label="t('nsa.s.contact')"
              :title="t('nsa.s.contact')" data-testid="nss-contact" style="flex:1;min-width:200px" /></div>
        </div>
        <div class="nss-row">
          <div><b>{{ t('nsa.s.approval') }}</b></div>
          <div class="nss-v">
            <label class="nss-radio"><input v-model="f.approval" type="radio" value="auto" /> {{ t('nsa.s.ap_auto') }}</label>
            <label class="nss-radio"><input v-model="f.approval" type="radio" value="platform" data-testid="nss-approval-platform" /> {{ t('nsa.s.ap_platform') }}
              <span class="small muted">（{{ t('nsa.s.ap_hint') }}）</span></label>
          </div>
        </div>
        <div class="nss-row">
          <div><b>{{ t('nsa.s.countries') }}</b><div class="small muted">{{ t('nsa.s.countries_hint') }}</div></div>
          <div class="nss-v">
            <span v-if="f.countries.length === 0" class="tag">{{ t('nsa.s.any_country') }}</span>
            <span v-for="cc in f.countries" :key="cc" class="tag nss-chip" :data-country="cc">{{ name(cc) }}
              <button type="button" :aria-label="t('delete')" @click="dropCountry(cc)">×</button></span>
            <select data-testid="nss-country" @change="addCountry">
              <option value="">{{ t('nsa.s.add_country') }}</option>
              <option v-for="cc in choices" :key="cc" :value="cc">{{ name(cc) }}</option>
            </select>
            <span class="small muted" style="flex-basis:100%">{{ t('nsa.s.countries_sms') }}</span>
          </div>
        </div>
        <div class="nss-row">
          <div><b>{{ t('nsa.s.per_ip') }}</b></div>
          <div class="nss-v">
            <label class="nss-num"><input v-model.number="f.per_ip_day" type="number" min="1" max="1000" required /> {{ t('nsa.s.n_stores') }}</label>
            <span class="nss-gap">{{ t('nsa.s.new_days') }}</span>
            <label class="nss-num"><input v-model.number="f.new_days" type="number" min="1" max="365" required data-testid="nss-new-days" /> {{ t('nsa.s.n_days') }}</label>
          </div>
        </div>
        <div class="nss-row top">
          <div><b>{{ t('nsa.s.limits') }}</b></div>
          <table class="data nss-limits">
            <thead><tr><th>{{ t('nsa.s.item') }}</th><th>{{ t('nsa.s.while_new') }}</th><th>{{ t('nsa.s.after') }}</th></tr></thead>
            <tbody>
              <tr><td>{{ t('nsa.s.sms') }}</td><td><label class="nss-num">{{ t('nsa.s.per_day') }} <input v-model.number="f.new_sms_day" type="number" min="0" max="100000" required data-testid="nss-sms" /> {{ t('nsa.s.texts') }}</label></td>
                <td class="muted">{{ t('nsa.s.no_cap') }}</td></tr>
              <tr><td>{{ t('nsa.s.vision') }}</td><td><label class="nss-num">{{ t('nsa.s.per_day') }} <input v-model.number="f.new_vision_day" type="number" min="0" max="10000" required /> {{ t('nsa.s.pics') }}</label></td>
                <td class="muted">{{ t('nsa.s.platform_cap') }}</td></tr>
              <tr><td>{{ t('nsa.s.staff') }}</td><td><label class="nss-num"><input v-model.number="f.new_staff_max" type="number" min="0" max="10000" required /> {{ t('nsa.s.people') }}</label></td>
                <td class="muted">{{ t('nsa.s.no_limit') }}</td></tr>
              <tr><td>{{ t('nsa.s.upload') }}</td><td><label class="nss-num"><input v-model.number="f.new_upload_mb" type="number" min="1" max="1000000" required /> MB</label></td>
                <td class="muted">{{ t('nsa.s.storage') }}</td></tr>
              <tr><td>{{ t('nsa.s.stored') }}</td><td><label class="nss-radio"><input v-model="f.new_stored_value" type="checkbox" /> {{ t(f.new_stored_value ? 'nsa.s.can' : 'nsa.s.cannot') }}</label></td>
                <td class="muted">{{ t('nsa.s.can') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="nss-row">
          <div><b>{{ t('nsa.s.report_hide') }}</b></div>
          <div class="nss-v">
            <label class="nss-num"><input v-model.number="f.report_hide" type="number" min="1" max="100" required /> {{ t('nsa.s.times') }}</label>
            <span class="nss-gap">{{ t('nsa.s.archive_days') }}</span>
            <label class="nss-num"><input v-model.number="f.archive_days" type="number" min="14" max="3650" required /> {{ t('nsa.s.n_days') }}</label>
          </div>
        </div>
        <div class="nss-row top">
          <div><b>{{ t('nsa.s.brands') }}</b><div class="small muted">{{ t('nsa.s.brands_hint') }}</div></div>
          <textarea v-model="brands" rows="4" data-testid="nss-brands" placeholder="Jollibee&#10;McDonald's"></textarea>
        </div>
        <div class="nss-row">
          <div><b>{{ t('nsa.s.otp_alert') }}</b></div>
          <div class="nss-v"><label class="nss-num"><input v-model.number="f.otp_alert_day" type="number" min="1" max="10000000" required style="width:110px" /> {{ t('nsa.s.codes') }}</label></div>
        </div>
        <div class="nss-row">
          <div><b>{{ t('nsa.s.captcha') }}</b></div>
          <div class="nss-v"><span class="tag" :class="funnel?.captcha_on ? 'ok' : ''" data-testid="nss-captcha">{{ t(funnel?.captcha_on ? 'nsa.s.captcha_on' : 'nsa.s.captcha_off') }}</span>
            <router-link to="/admin/settings" class="small">{{ t('nsa.s.captcha_hint') }}</router-link></div>
        </div>
        <div class="nss-foot">
          <span v-if="f.updated_by" class="small muted">{{ t('nsa.s.updated', { who: f.updated_by, time: fmtDateTime(f.updated_at ?? null) }) }}</span>
          <span class="grow"></span>
          <span v-if="saved" class="small" style="color:var(--ok)" data-testid="nss-saved">✓ {{ t('nsa.s.saved') }}</span>
          <button class="btn primary" :disabled="saving" data-testid="nss-save">{{ t('nsa.s.save') }}</button>
        </div>
      </form>

      <div class="nss-side">
        <div v-if="funnel" class="card" data-testid="signup-funnel">
          <div class="head"><h2>{{ t('nsa.fn.title') }}</h2><span class="small muted">{{ t('nsa.fn.sub', { n: funnel.days }) }}</span></div>
          <div v-for="s in funnel.steps" :key="s.key" class="nss-bar" :data-step="s.key" :data-count="s.count">
            <span>{{ t('nsa.fn.' + s.key) }}</span>
            <i><b :class="{ worst: s.key === funnel.worst }" :style="{ width: share(s.count) + '%' }"></b></i>
            <span class="num"><b>{{ s.count }}</b> <span class="small muted">{{ share(s.count) }}%</span></span>
          </div>
          <div v-if="first === 0" class="small muted">{{ t('nsa.fn.none') }}</div>
          <div v-else-if="funnel.worst || funnel.tried" class="nss-note">
            <template v-if="funnel.worst">{{ t('nsa.fn.worst', { step: t('nsa.fn.' + funnel.worst), n: lost }) }}</template>
            <template v-if="funnel.tried">{{ t('nsa.fn.tried', { tried: funnel.tried, opened: funnel.tried_opened }) }}</template>
          </div>
        </div>
        <div v-if="funnel" class="card" data-testid="signup-today">
          <h2 style="margin-bottom:8px">{{ t('nsa.td.title') }}</h2>
          <div class="nss-today">
            <span>{{ t('nsa.td.codes', { n: count(funnel.codes) }) }}</span><span>{{ t('nsa.td.created', { n: funnel.created }) }}</span>
            <span>{{ t('nsa.td.limited', { n: funnel.limited }) }}</span><span>{{ t('nsa.td.robots', { n: funnel.robots }) }}</span>
            <span>{{ t('nsa.td.refused', { n: funnel.refused }) }}</span>
          </div>
          <div style="margin-top:8px" :style="funnel.otp_all >= funnel.otp_alert ? 'color:var(--bad);font-weight:700' : ''">
            {{ t('nsa.td.otp', { n: count(funnel.otp_all), line: count(funnel.otp_alert) }) }}</div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.nss { display: grid; gap: 14px; }
.nss-grid { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(300px, 1fr); gap: 14px; align-items: start; }
.nss-side { display: grid; gap: 14px; }
.nss-form { padding-top: 4px; }
.nss-row { display: grid; grid-template-columns: 220px minmax(0, 1fr); gap: 6px 16px; align-items: center; padding: 12px 0; border-bottom: 1px solid var(--line); }
.nss-row.top { align-items: start; }
.nss-v { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 10px; min-width: 0; }
.nss-radio { display: inline-flex; align-items: center; gap: 6px; cursor: pointer; }
.nss-radio input { width: auto; }
.nss-num { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.nss-num input { width: 76px; }
.nss-limits td:last-child { white-space: nowrap; }
.nss-gap { margin-inline-start: 14px; }
.nss-chip { display: inline-flex; align-items: center; gap: 4px; }
.nss-chip button { border: 0; background: none; cursor: pointer; font-size: 14px; line-height: 1; padding: 0 2px; color: inherit; }
.nss-limits { border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
.nss-limits td, .nss-limits th { padding: 7px 10px; }
textarea { width: 100%; min-width: 0; }
.nss-foot { display: flex; align-items: center; gap: 12px; padding-top: 14px; }
.nss-bar { display: grid; grid-template-columns: 130px minmax(0, 1fr) 84px; align-items: center; gap: 10px; margin-bottom: 9px; }
.nss-bar i { display: block; height: 22px; background: #eceef0; border-radius: 4px; overflow: hidden; }
.nss-bar i b { display: block; height: 100%; background: #d9480f; border-radius: 4px; min-width: 2px; }
.nss-bar i b.worst { background: #f0a020; }
.nss-note { background: #fdf5dd; color: #7a5300; border-radius: 10px; padding: 10px 12px; font-size: 13px; margin-top: 6px; }
.nss-today { display: flex; flex-wrap: wrap; gap: 6px 14px; }
@media (max-width: 1100px) { .nss-grid { grid-template-columns: 1fr; } }
@media (max-width: 767px) { .nss-row { grid-template-columns: 1fr; } .nss-bar { grid-template-columns: 96px minmax(0, 1fr) 74px; } }
</style>
