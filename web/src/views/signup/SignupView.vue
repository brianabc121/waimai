<script setup lang="ts">
// Opening a store yourself (docs/MERCHANT_SIGNUP_DESIGN.md §5): three screens,
// the number with its code and a password, the store, and where it is. The
// store is made at once and its owner goes straight to the back office; the
// store gets ready there until the owner opens it.
import './signupStrings'
import '../../orderKind'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { countryName, dialOf, prettyPhone } from '../../dial'
import { splitE164 } from '../../phone'
import type { PhoneResult } from '../../phone'
import { isPhoneCheck } from '../../phoneMsg'
import { rateText } from '../../feeRate'
import { refusedStatus } from '../../httpStatus'
import { intlTag, locale, t } from '../../i18n'
import { mallSpot } from '../../mall'
import { mapsKey, type Region } from '../../maps'
import { signedUp } from '../../session'
import PhoneInput from '../PhoneInput.vue'
import LangButton from '../LangButton.vue'
import PlacePicker from '../PlacePicker.vue'
import type { Picked } from '../../picked'
import { guessCountry } from './guess'
import { HIRE_INDS, hireTree, indIcon, indName, loadHireTree } from '../../jobs'

const route = useRoute(), router = useRouter()
const from = typeof route.query.from === 'string' ? route.query.from : ''
const opened = Date.now()

const step = ref(1)
const error = ref(''), busy = ref(false)
// The platform's settings (docs/MERCHANT_SIGNUP_DESIGN.md §8.5, §8.6): the
// sign-up may be closed, open in some countries only, or need the
// platform's agreement before opening; captcha_key is the human check's.
// hire_only_off: where a business may not sign up only to hire (docs/OPEN_HIRING_DESIGN.md §4.3)
// homes_only_off: where homes are not open, so a real estate agent may not sign up (docs/HOMES_DESIGN.md FY55)
const cfg = ref<{ open: boolean; contact?: string; countries: string[]; approval: boolean; captcha_key?: string; hire_only_off?: string[]; homes_only_off?: string[] } | null>(null)
const allowed = (cc: string) => !cfg.value?.countries.length || cfg.value.countries.includes(cc.toUpperCase())
const dialAllowed = computed(() => !cfg.value?.countries.length || cfg.value.countries.some(cc => dialOf(cc) === (splitE164(phone.value)?.dial ?? '')))
// From "My": the customer's number is already verified and is used as it is.
const mine = reactive({ checked: false, phone: '', hasAccount: false })
const asCustomer = computed(() => !!mine.phone)

// ---- the first screen ----
// phone is the whole number (E.164); the box starts on the country guessed.
const country = ref('')
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const phoneRes = ref<PhoneResult | null>(null)
const phone = ref(''), code = ref(''), password = ref(''), name = ref(''), agreed = ref(false)
const sentTo = ref(''), devCode = ref(''), wait = ref(0), sending = ref(false)
const taken = ref(false)
let timer = 0
const full = computed(() => phone.value)
const phoneOk = computed(() => !!phone.value && !phoneRes.value?.error)
function countdown(n: number) {
  wait.value = n
  clearInterval(timer)
  timer = window.setInterval(() => { if (--wait.value <= 0) clearInterval(timer) }, 1000)
}
onBeforeUnmount(() => clearInterval(timer))

function describe(e: unknown): string {
  if (!(e instanceof ApiError)) return String(e)
  if (isPhoneCheck(e.code)) { void nextTick(() => phoneBox.value?.showError(e.code, e.details)); return '' }
  switch (e.code) {
    case 'NETWORK': return t('offline')
    case 'PHONE_REGISTERED': taken.value = true; return t('su.e.phone_taken')
    case 'OTP_INVALID': return t('su.e.bad_code')
    case 'OTP_WAIT': return t('su.e.wait')
    case 'OTP_DAILY_LIMIT': return t(e.details?.retry === 'hour' ? 'su.e.hour' : 'su.e.daily')
    case 'SMS_FAILED': return t('su.e.sms')
    case 'SIGNUP_LIMIT': return t('su.e.limit')
    case 'SIGNUP_CLOSED': if (cfg.value) cfg.value.open = false; return t('su.e.closed')
    case 'SIGNUP_COUNTRY': return t('su.e.not_here')
    case 'HIRE_ONLY_CLOSED': return t('su.e.hire_only')
    case 'HOMES_ONLY_CLOSED': return t('su.e.homes_only')
    case 'CAPTCHA_REQUIRED': void showCaptcha(); return t('su.e.captcha')
    case 'CAPTCHA_INVALID': void showCaptcha(); return t('su.e.captcha_bad')
    case 'RATE_LIMITED': case 'VALIDATION': return t('su.e.try_again')
    default: return e.message
  }
}

// ---- the human check, asked only of a busy address (§8.5) ----
const captcha = ref(''), captchaOn = ref(false)
const captchaBox = ref<HTMLElement | null>(null)
let captchaWidget: string | undefined
type Turnstile = { render(el: HTMLElement, o: Record<string, unknown>): string; reset(id?: string): void }
function turnstile(): Promise<Turnstile> {
  const w = window as unknown as { turnstile?: Turnstile }
  if (w.turnstile) return Promise.resolve(w.turnstile)
  return new Promise((resolve, reject) => {
    const sc = document.createElement('script')
    sc.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
    sc.async = true
    sc.onload = () => w.turnstile ? resolve(w.turnstile) : reject(new Error('turnstile'))
    sc.onerror = () => reject(new Error('turnstile'))
    document.head.appendChild(sc)
  })
}
async function showCaptcha() {
  captcha.value = ''
  if (!cfg.value?.captcha_key) return
  captchaOn.value = true
  try {
    const ts = await turnstile()
    if (captchaWidget !== undefined) { ts.reset(captchaWidget); return }
    await new Promise(r => setTimeout(r))
    if (!captchaBox.value) return
    captchaWidget = ts.render(captchaBox.value, { sitekey: cfg.value.captcha_key, language: locale.value,
      callback: (tok: string) => { captcha.value = tok; error.value = '' }, 'expired-callback': () => { captcha.value = '' } })
  } catch { error.value = t('su.e.captcha_load') }
}

async function sendCode() {
  error.value = ''; taken.value = false
  if (!phoneBox.value?.check()) return
  if (!dialAllowed.value) { error.value = t('su.e.not_here'); return }
  if (wait.value > 0 || sending.value) return
  sending.value = true
  try {
    const r = await post<{ dev_code?: string }>('/signup/otp', { phone: full.value, captcha: captcha.value })
    captcha.value = ''; captchaOn.value = false
    sentTo.value = full.value
    countdown(60)
    devCode.value = r.dev_code ?? ''
    if (r.dev_code) code.value = r.dev_code
  } catch (e) {
    error.value = describe(e)
    // A code sent less than a minute ago is still good: let them type it.
    if (e instanceof ApiError && e.code === 'OTP_WAIT') { sentTo.value = full.value; countdown(60) }
  } finally { sending.value = false }
}
// The number changed after the code was sent: that code was for the old one.
watch(full, f => { if (sentTo.value && f !== sentTo.value) { sentTo.value = ''; code.value = ''; devCode.value = '' } })

function check1(): string {
  if (!asCustomer.value) {
    if (!/^\d{6}$/.test(code.value)) return t('su.e.code')
  }
  if (password.value.length < 8) return t('su.e.password')
  if (!name.value.trim()) return t('su.e.name')
  if (!agreed.value) return t('su.e.agree')
  return ''
}

// ---- the second screen ----
// The industry (docs/OPEN_HIRING_DESIGN.md §4.3): food has its kinds (the
// mall's defaults by them; billiards and karaoke sign up here too), retail
// is "mart", any other is its own code.
const FOOD_TYPES = ['quick', 'full', 'tea', 'bakery', 'venue', 'other'] as const
// The ways of selling, in two groups (docs/ORDER_KIND_DESIGN.md §9): goods,
// and services; both can be ticked. Only hiring stands alone.
const MODES = [
  { key: 'delivery', g: 'goods', icon: 'M5.5 17.5a2.5 2.5 0 1 0 0-.01M18.5 17.5a2.5 2.5 0 1 0 0-.01M8 17.5h7l2.5-6H13l-2-4H8M15.5 6.5h2l1 5' },
  { key: 'pickup', g: 'goods', icon: 'M6 8h12l-1 12H7zM9 8V6.5a3 3 0 0 1 6 0V8' },
  { key: 'dine_in', g: 'goods', icon: 'M4 10h16M6 10v9M18 10v9M8 10V6h8v4M9 14h6' },
  { key: 'visit', g: 'service', icon: 'M4 20V9l8-5 8 5v11M9 20v-6h6v6M16.5 3.5l1 2' },
  { key: 'home', g: 'service', icon: 'M3 11.5 12 4l9 7.5M5.5 10v10h13V10M14.5 14.5a2.5 2.5 0 1 1-5 0c0-1.8 2.5-4 2.5-4s2.5 2.2 2.5 4z' },
  // a parcel agent (docs/PARCEL_DESIGN.md §5.1): with goods if they like, never only hiring
  { key: 'parcel', g: 'parcel', icon: 'M3.5 7.5 12 3l8.5 4.5v9L12 21l-8.5-4.5zM3.5 7.5 12 12l8.5-4.5M12 12v9' },
  // only to hire, nothing sold here (yet): the others go
  { key: 'hire', g: 'hire', icon: 'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM2 21a7 7 0 0 1 14 0M19 8v6M16 11h6' },
  // a real estate agent (docs/HOMES_DESIGN.md FY55): only lists homes, alone like hiring
  { key: 'homes', g: 'homes', icon: 'M3 11.5 12 4l9 7.5M5.5 10v10h13V10M10 20v-5h4v5' },
] as const
const MODE_GROUPS = ['goods', 'service', 'parcel', 'hire', 'homes'] as const
// the ways that stand alone, with nothing sold
const ALONE = ['hire', 'homes']
// industries that sell services by default (§9): a hair or beauty place takes bookings
const SERVICE_INDS = ['beauty', 'education']
// a beauty place says which (docs/SERVICE_DESIGN.md §4): its staff's word, examples and rules follow
const BEAUTY_TYPES = ['hair', 'nails', 'skin', 'massage', 'pet', 'photo'] as const
// a repair business may be a car wash
const REPAIR_TYPES = ['repair', 'car'] as const
// a transport business may be a parcel agent (集运), which ships parcels by default
const TRANSPORT_TYPES = ['parcel', 'transport'] as const
// a school may be a gym or yoga studio, or tutoring: both run classes (§5.11)
const EDU_TYPES = ['fitness', 'tutor', 'education'] as const
// kinds of store that take bookings, whatever their industry
const SERVICE_TYPES: readonly string[] = [...BEAUTY_TYPES, 'car', 'venue', 'fitness', 'tutor']
// industries and kinds that come to homes (家政, 维修上门, §5.9 of SERVICE_DESIGN)
const HOME_INDS = ['domestic']
const HOME_TYPES: readonly string[] = ['repair']
// from the jobs channel: a business that only hires, to start with; from
// the homes channel (房屋), a real estate agent
const forJobs = from === 'jobs', forHomes = from === 'homes'
const store = ref(''), type = ref(''), modes = ref<string[]>(forJobs ? ['hire'] : forHomes ? ['homes'] : ['delivery', 'pickup'])
const ind = ref(forJobs ? '' : 'food')
const industries = computed(() => hireTree.value ? hireTree.value.industries.filter(i => i.active).map(i => i.code) : [...HIRE_INDS])
// the first eight, then "更多"
const allInds = ref(false)
const indsShown = computed(() => allInds.value || industries.value.indexOf(ind.value) >= 7 ? industries.value : industries.value.slice(0, 7))
function pickInd(i: string) {
  ind.value = i
  type.value = i === 'food' ? (FOOD_TYPES.includes(type.value as any) ? type.value : '') : i === 'beauty' ? (BEAUTY_TYPES.includes(type.value as any) ? type.value : 'hair')
    : i === 'repair' ? (REPAIR_TYPES.includes(type.value as any) ? type.value : 'repair')
    : i === 'transport' ? (TRANSPORT_TYPES.includes(type.value as any) ? type.value : 'parcel')
    : i === 'education' ? (EDU_TYPES.includes(type.value as any) ? type.value : 'fitness') : i === 'retail' ? 'mart' : i
  followModes()
}
function pickType(k: string) {
  type.value = k
  followModes()
}
// the default ways of selling follow the industry and the kind, until the owner picks them
function followModes() {
  if (!modesTouched.value && !hireOnly.value && !homesOnly.value) modes.value = type.value === 'parcel' ? ['parcel'] : HOME_INDS.includes(ind.value) || HOME_TYPES.includes(type.value) ? ['home']
    : SERVICE_INDS.includes(ind.value) || SERVICE_TYPES.includes(type.value) ? ['visit'] : ['delivery', 'pickup']
}
const hireOnly = computed(() => modes.value.includes('hire'))
const homesOnly = computed(() => modes.value.includes('homes'))
const modesTouched = ref(false)
function toggle(m: string) {
  modesTouched.value = true
  if (ALONE.includes(m)) { modes.value = modes.value.includes(m) ? ['delivery', 'pickup'] : [m]; return }
  const rest = modes.value.filter(x => !ALONE.includes(x))
  modes.value = rest.includes(m) ? rest.filter(x => x !== m) : [...rest, m]
}
function check2(): string {
  if (!store.value.trim()) return t('su.e.store')
  if (!type.value && !homesOnly.value) return t(ind.value === 'food' ? 'su.e.food_type' : 'su.e.type')
  if (!modes.value.length) return t('su.e.modes')
  return ''
}

// ---- the third screen ----
// On the map, like the customers' addresses; without a map key on the
// platform, the country from a list and the city and street typed.
const hasMap = ref<boolean | null>(null), picking = ref(false)
const place = reactive({ lat: null as number | null, lng: null as number | null, name: '', address: '', region: null as Region | null, unit: '' })
const manual = reactive({ country: '', city: '', address: '' })
const countries = ref<string[]>([])
// fee: what the platform charges a store opened there, by where an order is placed (docs/PLATFORM_FEE_DESIGN.md §4.13)
interface WhereFee { mall_bp: number; web_bp: number; own_bp: number }
interface Where { currency: string; timezone: string; fee?: WhereFee }
const where = reactive<{ currency: string; timezone: string; fee: WhereFee | null }>({ currency: '', timezone: '', fee: null })
const setWhere = (r: Where) => Object.assign(where, { currency: r.currency, timezone: r.timezone, fee: r.fee ?? null })
const countryCode = computed(() => hasMap.value ? place.region?.country_code ?? '' : manual.country)
const countryList = computed(() => {
  const tag = intlTag()
  return countries.value.map(cc => ({ cc, name: countryName(cc, tag) })).sort((a, b) => a.name.localeCompare(b.name, tag))
})
const start = computed(() => place.lat != null && place.lng != null ? { lat: place.lat, lng: place.lng } : mallSpot())
function picked(p: Picked) {
  Object.assign(place, { lat: p.lat, lng: p.lng, name: p.name, address: p.address, region: p.region ?? null })
  picking.value = false
  error.value = ''
}
let whereSeq = 0, whereOf = ''
const whereLost = ref(false)
// the answer for the place on the page, while it is on its way
let reading: Promise<void> | null = null
function readWhere(cc: string) {
  const run: Promise<void> = askWhere(cc).finally(() => { if (reading === run) reading = null })
  reading = run
  return run
}
async function askWhere(cc: string) {
  const seq = ++whereSeq
  // what was read is of the place before: until this one's answer is here,
  // and when none comes, no money, clock or rate is said (another country's
  // rate stayed on the page: review d70f746 F02+F03+F04-11)
  if (cc !== whereOf) { whereOf = cc; Object.assign(where, { currency: '', timezone: '', fee: null }) }
  where.fee = null; whereLost.value = false
  const q = new URLSearchParams({ cc, lat: String(place.lat ?? 0), lng: String(place.lng ?? 0), modes: modes.value.join(',') })
  try {
    const r = await get<Where>('/signup/where?' + q)
    if (seq === whereSeq) setWhere(r)
  } catch (e) {
    if (seq !== whereSeq) return
    Object.assign(where, { currency: '', timezone: '', fee: null })
    // too many asked at once says nothing of the country (review bea0966 F02+F03+F04-6)
    whereLost.value = !(e instanceof ApiError && refusedStatus(e.status))
  }
}
watch(countryCode, cc => {
  if (!cc) { whereSeq++; whereOf = ''; whereLost.value = false; Object.assign(where, { currency: '', timezone: '', fee: null }); return }
  void readWhere(cc)
})
// A pin moved inside the same country can change the time zone (the US, Russia …).
watch(() => [place.lat, place.lng], () => {
  if (countryCode.value && place.lat != null) void readWhere(countryCode.value)
})
// another way of selling can be charged another rate
watch(() => modes.value.join(','), () => { if (countryCode.value) void readWhere(countryCode.value) })
// what the platform charges, said before the store is made: the rates the
// server has for a store there, never a number of the page's own
const feeNote = computed(() => {
  const f = where.fee
  if (!f || hireOnly.value || homesOnly.value || (!f.mall_bp && !f.web_bp && !f.own_bp)) return ''
  return t(f.own_bp ? 'su.fee_all' : 'su.fee', { mall: rateText(f.mall_bp), web: rateText(f.web_bp), own: rateText(f.own_bp) })
})
const regionLine = computed(() => {
  const r = place.region
  return r ? [r.district, r.city, r.province, r.country].filter(Boolean).join(', ') : ''
})
function check3(): string {
  if (hasMap.value) {
    if (place.lat == null) return t('su.e.place')
  } else if (!manual.country || !manual.city.trim() || !manual.address.trim()) return t('su.e.manual')
  if (!where.currency) return t(whereLost.value ? 'su.e.where' : 'su.e.country')
  if (!allowed(countryCode.value)) return t('su.e.not_here')
  if (hireOnly.value && cfg.value?.hire_only_off?.includes(countryCode.value.toUpperCase())) return t('su.e.hire_only')
  if (homesOnly.value && cfg.value?.homes_only_off?.includes(countryCode.value.toUpperCase())) return t('su.e.homes_only')
  return ''
}

function next() {
  if (step.value === 1 && !asCustomer.value && !phoneBox.value?.check()) { error.value = ''; return }
  const e = step.value === 1 ? check1() : check2()
  error.value = e
  if (!e) step.value++
}
function back() { error.value = ''; if (step.value > 1) step.value--; else router.back() }

// The browser's own random mark, kept on this device: many stores opened from
// one device are worth a look (§8.3).
function device(): string {
  try {
    let d = localStorage.getItem('signup_device')
    if (!d) { d = Array.from(crypto.getRandomValues(new Uint8Array(12)), b => b.toString(16).padStart(2, '0')).join(''); localStorage.setItem('signup_device', d) }
    return d
  } catch { return '' }
}

// A field nobody sees: robots fill it in (§8.5).
const website = ref('')

// made: the store /signup opened. Signing in after it is its own step: when
// only that failed, pressing again signs in and does not ask for a second
// store, which the server refuses as 手机号已注册 (review 5b80f72 F03-11).
const made = ref(0)
async function enter(branchId: number) {
  busy.value = true; error.value = ''
  try {
    await signedUp(branchId)
    router.replace('/merchant/start')
  } catch { error.value = t('su.made_retry') }
  finally { busy.value = false }
}
async function create() {
  if (busy.value) return
  if (made.value) return enter(made.value)
  // picked and pressed at once: what the server has for this place is waited
  // for, or a country that is open was said to be closed (review bea0966 F02+F03+F04-6)
  error.value = ''; busy.value = true
  for (let one = reading; one; one = reading) await one
  error.value = check3()
  if (error.value) { busy.value = false; return }
  const r = place.region
  const where3 = hasMap.value
    ? { country_code: r?.country_code ?? '', country: r?.country ?? '', province: r?.province ?? '', city: r?.city ?? '',
        district: r?.district ?? '', postal_code: r?.postal_code ?? '', address: [place.name, place.address].filter(Boolean).join(', '),
        unit: place.unit.trim(), lat: place.lat, lng: place.lng }
    : { country_code: manual.country, country: countryName(manual.country, 'en'), city: manual.city.trim(), address: manual.address.trim(), unit: '' }
  try {
    const out = await post<{ branch_id: number; slug: string }>('/signup', {
      phone: asCustomer.value ? '' : full.value, code: asCustomer.value ? '' : code.value, as_customer: asCustomer.value,
      password: password.value, display_name: name.value.trim(),
      store_name: store.value.trim(), business_type: homesOnly.value ? 'real_estate' : type.value, modes: modes.value,
      place: where3, agree: agreed.value, from: from || 'other', device: device(), lang: locale.value,
      website: website.value, elapsed_ms: Date.now() - opened,
    })
    made.value = out.branch_id
  } catch (e) {
    error.value = describe(e)
    // The number or its code was the trouble: back to where they are typed.
    if (e instanceof ApiError && (['OTP_INVALID', 'PHONE_REGISTERED', 'PHONE_NOT_VERIFIED'].includes(e.code) || isPhoneCheck(e.code))) {
      step.value = 1
      if (e.code === 'OTP_INVALID') code.value = ''
    }
  } finally { busy.value = false }
  if (made.value) await enter(made.value)
}

onMounted(async () => {
  void loadHireTree().catch(() => {})
  // from "My" and from the jobs and the homes channel the signed-in customer's number is used
  if (from === 'me' || forJobs || forHomes) {
    const r = await get<{ verified: boolean; phone?: string; has_account?: boolean }>('/signup/me').catch(() => null)
    if (r?.verified && r.phone) { mine.phone = r.phone; mine.hasAccount = !!r.has_account }
  }
  mine.checked = true
  cfg.value = await get<NonNullable<typeof cfg.value>>('/signup/config').catch(() => null)
  const cc = await guessCountry()
  country.value = cc
  hasMap.value = !!(await mapsKey().catch(() => ''))
  if (!hasMap.value) {
    const r = await get<{ countries: string[] }>('/signup/where').catch(() => null)
    countries.value = (r?.countries ?? []).filter(allowed)
    manual.country = countries.value.includes(cc) ? cc : ''
  }
})

const titles = ['su.s1', 'su.s2', 'su.s3']
const subs = computed(() => step.value === 1 ? t('su.no_review') : step.value === 2 ? t('su.s2_hint') : t(hireOnly.value ? 'su.s3_hint_ho' : homesOnly.value ? 'su.s3_hint_hm' : 'su.s3_hint'))
</script>

<template>
  <div class="su">
    <div class="su-card">
      <div class="su-bars" aria-hidden="true"><i v-for="n in 3" :key="n" :class="{ on: n <= step }"></i></div>
      <div class="su-head">
        <div>
          <h1>{{ step === 1 ? t('su.title') : t(titles[step - 1]) }}</h1>
          <div class="su-sub">{{ t('su.step', { n: step }) }} · {{ step === 1 ? t('su.s1') : subs }}</div>
        </div>
        <LangButton class="lang" />
      </div>

      <div v-if="cfg && !cfg.open" class="su-body" data-testid="su-closed">
        <div class="banner warn">{{ t('su.e.closed') }}</div>
        <div v-if="cfg.contact" class="muted" data-testid="su-closed-contact">{{ t('su.closed_contact', { c: cfg.contact }) }}</div>
        <RouterLink class="btn block big" to="/login">{{ t('su.login') }}</RouterLink>
      </div>

      <div v-else-if="mine.hasAccount" class="su-body" data-testid="su-has-account">
        <div class="banner info">{{ t('su.me_has') }}</div>
        <div class="muted small">{{ t('su.me_phone', { phone: prettyPhone(mine.phone) }) }}</div>
        <RouterLink class="btn primary block big" to="/login">{{ t('su.me_office') }}</RouterLink>
      </div>

      <form v-else class="su-body" data-testid="signup" :data-step="step" @submit.prevent="step < 3 ? next() : create()">
        <input v-model="website" class="su-hp" name="website" tabindex="-1" autocomplete="off" aria-hidden="true" />
        <div v-if="error" class="banner bad" data-testid="su-error">
          {{ error }}
          <RouterLink v-if="taken" class="su-link" to="/login" data-testid="su-to-login">{{ t('su.login') }}</RouterLink>
        </div>

        <template v-if="step === 1">
          <template v-if="asCustomer">
            <div class="banner ok" data-testid="su-verified">{{ t('su.verified', { phone: prettyPhone(mine.phone) }) }}</div>
          </template>
          <template v-else>
            <div class="su-field"><span>{{ t('su.phone') }}</span>
              <PhoneInput ref="phoneBox" v-model="phone" class="su-pinp" use="sms" required :country="country" :label="t('su.phone')" :dial-label="t('su.phone')"
                testid="su-phone" dial-testid="su-dial" @result="r => phoneRes = r" />
            </div>
            <label class="su-field"><span>{{ t('su.code') }}</span>
              <div class="su-inp">
                <input v-model="code" class="su-code" inputmode="numeric" maxlength="6" autocomplete="one-time-code" :placeholder="t('su.code_ph')" data-testid="su-code"
                  @input="code = code.replace(/[^0-9]/g, '')" />
                <button type="button" class="su-act" :disabled="wait > 0 || sending" data-testid="su-send" @click="sendCode">
                  {{ wait > 0 ? t('su.resend_in', { n: wait }) : sentTo ? t('su.resend') : t('su.get_code') }}</button>
              </div>
              <div v-show="captchaOn" ref="captchaBox" class="su-captcha" data-testid="su-captcha"></div>
              <small v-if="sentTo" class="muted" data-testid="su-sent">{{ t('su.sent', { phone: prettyPhone(sentTo) }) }}<template v-if="devCode"> · {{ t('dev_code') }} {{ devCode }}</template></small>
            </label>
          </template>
          <label class="su-field"><span>{{ t('su.password') }}</span>
            <input v-model="password" type="password" autocomplete="new-password" :placeholder="t('su.password_ph')" data-testid="su-password" /></label>
          <label class="su-field"><span>{{ t('su.name') }}</span>
            <input v-model="name" maxlength="40" autocomplete="name" :placeholder="t('su.name_ph')" data-testid="su-name" /></label>
          <label class="su-agree"><input v-model="agreed" type="checkbox" data-testid="su-agree" />
            <span>{{ t('su.agree') }}<a href="/merchant-terms.html" target="_blank" rel="noopener">{{ t('su.terms') }}</a>{{ t('su.and') }}<a href="/privacy.html" target="_blank" rel="noopener">{{ t('su.privacy') }}</a></span></label>
        </template>

        <template v-else-if="step === 2">
          <div class="su-note lic" data-testid="su-no-licence">{{ t('su.no_licence') }}</div>
          <label class="su-field"><span>{{ t('su.store') }}</span>
            <input v-model="store" maxlength="40" :placeholder="t('su.store_ph')" data-testid="su-store" /></label>
          <div v-if="!homesOnly" class="su-field"><span>{{ t('su.industry') }}</span>
            <div class="su-inds" role="radiogroup">
              <button v-for="i in indsShown" :key="i" type="button" role="radio" :aria-checked="ind === i" class="su-ind" :class="{ on: ind === i }"
                :data-testid="'su-ind-' + i" @click="pickInd(i)">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon(i)" /></svg>
                <span>{{ indName(i) }}</span></button>
              <button v-if="indsShown.length < industries.length" type="button" class="su-ind more" data-testid="su-ind-more" @click="allInds = true">{{ t('su.ind_more', { n: industries.length - indsShown.length }) }}</button>
            </div>
            <div v-if="ind === 'food' || ind === 'beauty' || ind === 'repair' || ind === 'transport' || ind === 'education'" class="su-chips" role="radiogroup">
              <button v-for="k in (ind === 'food' ? FOOD_TYPES : ind === 'beauty' ? BEAUTY_TYPES : ind === 'transport' ? TRANSPORT_TYPES : ind === 'education' ? EDU_TYPES : REPAIR_TYPES)" :key="k" type="button" role="radio"
                :aria-checked="type === k" class="su-chip" :class="{ on: type === k }"
                :data-testid="'su-type-' + k" @click="pickType(k)">{{ t('su.t.' + k) }}</button>
            </div>
          </div>
          <div class="su-field"><span>{{ t('su.modes') }}</span>
            <template v-for="g in MODE_GROUPS" :key="g">
              <div v-if="!ALONE.includes(g)" class="su-mgrp" :data-testid="'su-mgrp-' + g">{{ t('su.g.' + g) }}</div>
              <button v-for="m in MODES.filter(x => x.g === g)" :key="m.key" type="button" role="checkbox" :aria-checked="modes.includes(m.key)" class="su-mode"
                :class="{ on: modes.includes(m.key) }" :data-testid="'su-mode-' + m.key" @click="toggle(m.key)">
                <span class="ic"><svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path :d="m.icon" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" /></svg></span>
                <span class="tx"><b>{{ t('su.m.' + m.key) }}</b><small>{{ t('su.m.' + m.key + '_sub') }}</small></span>
                <span class="box" aria-hidden="true">{{ modes.includes(m.key) ? '✓' : '' }}</span>
              </button>
            </template>
            <div class="su-note">{{ t(hireOnly ? 'su.m.hire_hint' : homesOnly ? 'su.m.homes_hint' : 'su.modes_hint') }}</div>
          </div>
        </template>

        <template v-else>
          <template v-if="hasMap">
            <div class="su-field"><span>{{ t('su.place') }}</span>
              <button type="button" class="su-place" data-testid="su-place" @click="picking = true">
                <span class="pin"><svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path d="M12 21s-6.5-6.1-6.5-11a6.5 6.5 0 0113 0c0 4.9-6.5 11-6.5 11z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" /><circle cx="12" cy="10" r="2.3" fill="none" stroke="currentColor" stroke-width="1.7" /></svg></span>
                <span class="txt">
                  <template v-if="place.lat != null">
                    <b>{{ place.name }}</b>
                    <small v-if="place.address">{{ place.address }}</small>
                    <small v-if="regionLine" data-testid="su-region">{{ regionLine }}</small>
                  </template>
                  <small v-else>{{ t('su.place_ph') }}</small>
                </span>
                <span class="chg">{{ place.lat != null ? t('su.place_change') : '›' }}</span>
              </button>
            </div>
            <label class="su-field"><span>{{ t('su.unit') }}</span>
              <input v-model="place.unit" maxlength="50" :placeholder="t('su.unit_ph')" data-testid="su-unit" /></label>
          </template>
          <template v-else-if="hasMap === false">
            <label class="su-field"><span>{{ t('su.country') }}</span>
              <select v-model="manual.country" data-testid="su-country">
                <option v-for="c in countryList" :key="c.cc" :value="c.cc">{{ c.name }}</option>
              </select></label>
            <label class="su-field"><span>{{ t('su.city') }}</span><input v-model="manual.city" maxlength="100" data-testid="su-city" /></label>
            <label class="su-field"><span>{{ t('su.address') }}</span><input v-model="manual.address" maxlength="200" data-testid="su-address" /></label>
          </template>
          <div v-if="whereLost" class="su-note lic" role="alert" data-testid="su-where-lost">{{ t('su.e.where') }}
            <button type="button" class="btn small" data-testid="su-where-retry" @click="readWhere(countryCode)">{{ t('retry') }}</button></div>
          <div v-if="where.currency" class="su-where" data-testid="su-where">
            <span>{{ t('su.where', { country: countryName(countryCode, intlTag()) }) }}</span>
            <span data-testid="su-currency">{{ t('su.currency', { c: where.currency }) }}</span>
            <span>{{ t('su.tz', { tz: where.timezone }) }}</span>
          </div>
          <div v-if="hireOnly" class="su-note" data-testid="su-ho-public">{{ t('su.ho_public') }}</div>
          <div v-if="homesOnly" class="su-note" data-testid="su-hm-public">{{ t('su.hm_public') }}</div>
          <div class="su-note">{{ t('su.where_hint') }}</div>
          <div v-if="feeNote" class="su-note" data-testid="su-fee">{{ feeNote }}</div>
          <div v-if="cfg?.approval" class="su-note" data-testid="su-approval">{{ t('su.approval_note') }}</div>
        </template>

        <div class="grow"></div>
        <div class="su-foot">
          <button v-if="step > 1" type="button" class="btn big su-prev" data-testid="su-prev" @click="back">{{ t('su.prev') }}</button>
          <button v-if="step < 3" class="btn primary big su-next" data-testid="su-next">{{ t('su.next') }}</button>
          <button v-else class="btn primary big su-next" :disabled="busy" data-testid="su-create">{{ busy ? t('su.creating') : t('su.create') }}</button>
        </div>
        <div v-if="step === 1 && from !== 'me'" class="su-have">{{ t('su.have_account') }} <RouterLink to="/login">{{ t('su.login') }}</RouterLink></div>
      </form>
    </div>
    <div v-if="picking" class="sheet-mask" @click.self="picking = false">
      <div class="sheet su-sheet">
        <PlacePicker :start="start" :name="place.name" region kind="shop" @done="picked" @close="picking = false" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.su { min-height: 100vh; background: var(--bg); display: flex; justify-content: center; }
.su-card { width: 100%; max-width: 520px; background: #fff; display: flex; flex-direction: column; min-height: 100vh; padding: 16px 22px 24px; }
.su-bars { display: flex; gap: 8px; margin-bottom: 18px; }
.su-bars i { flex: 1; height: 4px; border-radius: 2px; background: #eceef1; }
.su-bars i.on { background: var(--brand); }
.su-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; }
.su-head h1 { margin: 0; font-size: 24px; }
.su-sub { color: var(--muted); font-size: 14px; margin-top: 6px; }
.su-body { flex: 1; display: flex; flex-direction: column; gap: 14px; margin-top: 18px; }
.su-hp { position: absolute; left: -9999px; width: 1px; height: 1px; opacity: 0; }
.su-field { display: grid; gap: 6px; }
.su-field > span { font-size: 14px; color: var(--ink); }
.su-field > input, .su-field > select { height: 50px; border: 1px solid #d5d9de; border-radius: 10px; padding: 0 14px; font-size: 16px; background: #fff; }
.su-field > input:focus, .su-field > select:focus { border-color: var(--brand); box-shadow: 0 0 0 3px var(--brand-soft); outline: 0; }
.su-inp { display: flex; align-items: center; gap: 10px; border: 1px solid #d5d9de; border-radius: 10px; height: 50px; padding: 0 12px; background: #fff; }
.su-inp:focus-within { border-color: var(--brand); box-shadow: 0 0 0 3px var(--brand-soft); }
.su-inp input { border: 0; outline: 0; flex: 1; min-width: 0; font-size: 16px; padding: 0; background: none; height: 100%; }
.su-pinp :deep(.pi-row) { gap: 10px; border-color: #d5d9de; height: 50px; padding: 0 12px; }
.su-pinp :deep(.pi-row:focus-within) { border-color: var(--brand); box-shadow: 0 0 0 3px var(--brand-soft); }
.su-code { letter-spacing: .3em; font-variant-numeric: tabular-nums; }
.su-act { border: 0; background: none; color: var(--brand); font-weight: 600; font-size: 14px; white-space: nowrap; cursor: pointer; padding: 6px 0; }
.su-act:disabled { color: #9aa1ab; font-weight: 400; cursor: default; }
.su-agree { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; color: var(--muted); }
.su-agree input { margin-top: 2px; accent-color: var(--brand); }
.su-agree a { color: var(--brand); }
.su-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.su-inds { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.su-ind { display: grid; justify-items: center; gap: 4px; border: 1px solid #d5d9de; background: #fff; border-radius: 12px; padding: 9px 4px; font: inherit; font-size: 13px; color: var(--ink); cursor: pointer; text-align: center; }
.su-ind span { line-height: 1.25; overflow-wrap: anywhere; }
.su-ind svg { color: var(--muted); }
.su-ind.on { border-color: var(--brand); background: var(--brand-soft); color: var(--brand-dark); font-weight: 600; }
.su-ind.on svg { color: var(--brand); }
.su-ind.more { align-content: center; color: var(--muted); }
.su-note.lic { background: #fff7ed; border-radius: 10px; padding: 8px 10px; color: #8a4b12; }
@media (max-width: 380px) { .su-inds { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
.su-chip { border: 1px solid #d5d9de; background: #fff; border-radius: 20px; padding: 7px 14px; font-size: 14px; cursor: pointer; color: var(--ink); }
.su-chip.on { border-color: var(--brand); background: var(--brand-soft); color: var(--brand-dark); font-weight: 600; }
.su-mgrp { font-size: 12.5px; font-weight: 700; color: var(--muted); margin: 4px 2px 0; }
.su-mode { display: flex; align-items: center; gap: 12px; width: 100%; border: 1px solid #d5d9de; background: #fff; border-radius: 12px; padding: 12px 14px; cursor: pointer; text-align: start; font: inherit; color: inherit; }
.su-mode.on { border-color: var(--brand); background: #fffaf6; }
.su-mode .ic { width: 38px; height: 38px; border-radius: 10px; background: #f3f4f6; display: grid; place-items: center; flex: none; color: var(--muted); }
.su-mode.on .ic { background: var(--brand-soft); color: var(--brand); }
.su-mode .tx { flex: 1; min-width: 0; display: grid; gap: 2px; }
.su-mode .tx b { font-size: 15px; }
.su-mode .tx small { font-size: 12.5px; color: var(--muted); }
.su-mode .box { width: 20px; height: 20px; border-radius: 5px; border: 1.5px solid #c4c9cf; flex: none; display: grid; place-items: center; font-size: 13px; color: #fff; font-weight: 700; }
.su-mode.on .box { background: var(--brand); border-color: var(--brand); }
.su-captcha { margin-top: 8px; min-height: 65px; }
.su-note { background: #f6f7f9; border-radius: 10px; padding: 10px 12px; font-size: 13px; color: var(--muted); }
.su-place { display: flex; align-items: center; gap: 12px; width: 100%; padding: 12px; border: 1px solid #d5d9de; border-radius: 12px; background: #fff; text-align: start; cursor: pointer; font: inherit; color: inherit; }
.su-place .pin { width: 36px; height: 36px; border-radius: 50%; flex: none; display: grid; place-items: center; color: var(--brand); background: var(--brand-soft); }
.su-place .txt { flex: 1; min-width: 0; display: grid; gap: 3px; }
.su-place .txt b { font-size: 15px; overflow-wrap: anywhere; }
.su-place .txt small { font-size: 12.5px; color: var(--muted); overflow-wrap: anywhere; }
.su-place .chg { color: var(--brand); font-size: 14px; flex: none; }
.su-where { display: flex; flex-wrap: wrap; gap: 8px; }
.su-where span { background: #f3f4f6; border-radius: 6px; padding: 4px 10px; font-size: 13px; }
.grow { flex: 1; min-height: 8px; }
.su-foot { display: flex; gap: 10px; }
.su-prev { flex: 0 0 34%; border: 1px solid var(--brand); color: var(--brand); background: #fff; }
.su-next { flex: 1; }
.su-have { text-align: center; font-size: 14px; color: var(--muted); }
.su-have a, .su-link { color: var(--brand); font-weight: 600; margin-inline-start: 6px; }
.su-sheet { height: 94vh; max-height: 94vh; overflow: hidden; }
@media (min-width: 768px) {
  .su { align-items: center; padding: 32px 16px; }
  .su-card { min-height: 720px; border-radius: 20px; box-shadow: 0 10px 40px rgba(0, 0, 0, .08); max-width: 480px; padding: 24px 32px 28px; }
  .su-sheet { height: min(760px, 90vh); max-width: 640px; border-radius: 16px; margin: auto; }
}
</style>
