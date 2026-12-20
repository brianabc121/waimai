<script setup lang="ts">
// Opening a store from the head office (docs/CHAIN_DESIGN.md §6.3, Q3, Q4,
// mockup 03 on the right): three steps, the details, what to copy from which
// store, and the people. The new store starts getting ready (筹备中) with its
// opening guide, as a store opened by sign-up does.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { latest } from '../../retry'
import { ApiError, get, post } from '../../api'
import { countryName } from '../../dial'
import { intlTag, t } from '../../i18n'
import { mallSpot } from '../../mall'
import { mapsKey, type Region } from '../../maps'
import { money } from '../../moneyFmt'
import type { Picked } from '../../picked'
import { enterStore, reloadUser, session, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { hqError, mark, markColor, type HQCandidate, type HQCopyFrom, type HQOpened, type HQStores } from '../../hq'
import PlacePicker from '../PlacePicker.vue'

const props = defineProps<{ mid: number; data: HQStores }>()
const emit = defineEmits<{ close: []; opened: [] }>()

const step = ref(1)
const busy = ref(false)
const error = ref('')

// ---- step 1: the details ----
const MODES = ['delivery', 'pickup', 'dine_in', 'visit', 'home', 'parcel'] as const
const name = ref(''), phone = ref(''), phoneExt = ref('')
// the store's and the new manager's numbers, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null), mgrPhoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const modes = ref<string[]>(['delivery', 'pickup'])
function toggle(m: string) { modes.value = modes.value.includes(m) ? modes.value.filter(x => x !== m) : [...modes.value, m] }
const hasMap = ref<boolean | null>(null), picking = ref(false)
const place = reactive({ lat: null as number | null, lng: null as number | null, name: '', address: '', region: null as Region | null, unit: '' })
const manual = reactive({ country: '', city: '', address: '' })
const countries = ref<string[]>([])
const where = reactive({ currency: '', timezone: '' })
const countryCode = computed(() => hasMap.value ? place.region?.country_code ?? '' : manual.country)
const countryList = computed(() => {
  const tag = intlTag()
  return countries.value.map(cc => ({ cc, name: countryName(cc, tag) })).sort((a, b) => a.name.localeCompare(b.name, tag))
})
// the map starts at the store copied from, else where the mall would
const fromStore = computed(() => props.data.stores.find(s => s.id === from.value))
const start = computed(() => place.lat != null && place.lng != null ? { lat: place.lat, lng: place.lng } : mallSpot())
function picked(p: Picked) {
  Object.assign(place, { lat: p.lat, lng: p.lng, name: p.name, address: p.address, region: p.region ?? null })
  picking.value = false
  error.value = ''
}
let whereSeq = 0
watch(() => [countryCode.value, place.lat, place.lng], async () => {
  const cc = countryCode.value
  const seq = ++whereSeq
  // the last place's money and clock go first: one that cannot be looked up
  // shows none rather than the country before (review 5b80f72 F06-12)
  Object.assign(where, { currency: '', timezone: '' })
  if (!cc) return
  const q = new URLSearchParams({ cc, lat: String(place.lat ?? 0), lng: String(place.lng ?? 0) })
  const r = await get<{ currency: string; timezone: string }>('/signup/where?' + q).catch(() => null)
  if (seq === whereSeq && r) Object.assign(where, { currency: r.currency, timezone: r.timezone })
})
const regionLine = computed(() => {
  const r = place.region
  return r ? [r.district, r.city, r.province, r.country].filter(Boolean).join(', ') : ''
})
function check1(): string {
  if (!name.value.trim()) return t('ls.o.e.name')
  if (hasMap.value) {
    if (place.lat == null) return t('ls.o.e.place')
  } else if (!manual.country || !manual.city.trim() || !manual.address.trim()) return t('ls.o.e.manual')
  if (!modes.value.length) return t('ls.o.e.modes')
  return ''
}

// ---- step 2: what to copy, from which store ----
const from = ref(props.data.stores[0]?.id ?? 0)
const preview = ref<HQCopyFrom | null>(null)
const copy = reactive({ settings: true, items: true, templates: true, perms: true, tables: false })
const groups = ref<number[]>([])
// (review 5b80f72 F06-5: an older answer that comes last is dropped)
const fromTurn = latest()
watch(from, async id => {
  preview.value = null
  const mine = fromTurn.next()
  if (!id) return
  try {
    const r = await get<HQCopyFrom>(`/hq/${props.mid}/stores/${id}/copy`)
    if (mine()) preview.value = r
  } catch (e) { if (mine()) error.value = hqError(e) }
}, { immediate: true })
// goods, templates and settings carry prices: only between stores of one money
const curOff = computed(() => !!preview.value && !!where.currency && where.currency !== preview.value.currency)
// 12.25% as it is, not rounded to 12.3% (review 5b80f72 F06-13)
const pctText = (bp: number) => String(bp / 100) + '%'
const settingsLine = computed(() => {
  const p = preview.value
  if (!p) return ''
  return t('ls.o.c.settings_d', { tax: pctText(p.tax_rate_bp), incl: t(p.tax_inclusive ? 'ls.o.tax_in' : 'ls.o.tax_out'), svc: pctText(p.service_charge_bp),
    pack: money(p.packaging_fee, p.currency), open: p.open_time, close: p.close_time })
})
// copying the goods brings their templates along
watch(() => copy.items, v => { if (v) copy.templates = true })

// ---- step 3: the people ----
const mgrMode = ref<'pick' | 'new' | 'none'>('pick')
const mgr = ref(0)
const mgrNew = reactive({ username: '', password: '', display_name: '', phone: '' })
const people = ref<HQCandidate[]>([])
const q = ref('')
const bring = ref<Record<number, string>>({})
const shownPeople = computed(() => {
  const s = q.value.trim().toLowerCase()
  return people.value.filter(p => !s || [p.display_name, p.username, p.phone].some(v => v.toLowerCase().includes(s)))
})
const roleAt = (p: HQCandidate) => p.where.find(w => w.branch_id === from.value && !w.via)?.role ?? p.where.find(w => !w.via)?.role ?? 'cashier'
const whereText = (p: HQCandidate) => p.where.map(w => `${w.branch_name} · ${w.via ? t('ls.role.' + w.via) : t('role.' + w.role)}`).join('、')
function pickPerson(p: HQCandidate, on: boolean) {
  const next = { ...bring.value }
  if (on) next[p.user_id] = ['manager', 'cashier', 'staff'].includes(roleAt(p)) ? roleAt(p) : 'cashier'
  else delete next[p.user_id]
  bring.value = next
}
// the store's own people only: the boss and the head office are there already
const own = (p: HQCandidate) => p.where.some(w => !w.via && w.role !== 'owner')
const ownAll = computed(() => people.value.filter(own))
const ownPeople = computed(() => shownPeople.value.filter(own))
function check3(): string {
  if (mgrMode.value === 'pick' && !mgr.value) return t('ls.o.e.mgr_pick')
  if (mgrMode.value === 'new' && (!mgrNew.username.trim() || mgrNew.password.length < 8 || !mgrNew.display_name.trim())) return t('ls.o.e.mgr')
  return ''
}

function next() {
  if (step.value === 1 && phone.value && phoneBox.value && !phoneBox.value.check()) return
  error.value = step.value === 1 ? check1() : !from.value ? t('ls.o.e.from') : ''
  if (!error.value) step.value++
}
function back() { error.value = ''; step.value-- }

const done = ref<HQOpened | null>(null)
async function create() {
  if (busy.value) return
  error.value = check3()
  if (error.value) return
  if (mgrMode.value === 'new' && mgrNew.phone && mgrPhoneBox.value && !mgrPhoneBox.value.check()) return
  busy.value = true
  const r = place.region
  const where3 = hasMap.value
    ? { country_code: r?.country_code ?? '', country: r?.country ?? '', province: r?.province ?? '', city: r?.city ?? '',
        district: r?.district ?? '', postal_code: r?.postal_code ?? '', address: [place.name, place.address].filter(Boolean).join(', '),
        unit: place.unit.trim(), lat: place.lat, lng: place.lng }
    : { country_code: manual.country, country: countryName(manual.country, 'en'), city: manual.city.trim(), address: manual.address.trim(), unit: '' }
  const cp = curOff.value ? { settings: false, items: false, templates: false, perms: copy.perms, tables: copy.tables } : { ...copy }
  const manager = mgrMode.value === 'pick' ? { user_id: mgr.value } : mgrMode.value === 'new'
    ? { new: { username: mgrNew.username.trim(), password: mgrNew.password, display_name: mgrNew.display_name.trim(), phone: mgrNew.phone } } : null
  try {
    done.value = await post<HQOpened>(`/hq/${props.mid}/stores`, {
      name: name.value.trim(), phone: phone.value, phone_ext: phoneExt.value, modes: modes.value, place: where3, from: from.value, copy: cp, groups: groups.value,
      manager, people: Object.entries(bring.value).filter(([id]) => Number(id) !== mgr.value || mgrMode.value !== 'pick')
        .map(([id, role]) => ({ user_id: Number(id), role })),
    })
    await reloadUser()
    emit('opened')
  } catch (e) {
    error.value = hqError(e)
    // a number refused: shown under its box (the store's is on the first step)
    if (e instanceof ApiError && isPhoneCheck(e.code)) {
      if (e.details?.field === 'manager') mgrPhoneBox.value?.showError(e.code, e.details)
      else { step.value = 1; error.value = ''; setTimeout(() => phoneBox.value?.showError(e.code, e.details)) }
    }
    // a country of several time zones: back to where the place is picked
    // (review 5b80f72 B10-11)
    if (e instanceof ApiError && e.code === 'PLACE_NEEDED') step.value = 1
  }
  busy.value = false
}
function goGuide() {
  const r = session.user?.roles.find(x => x.branch_id === done.value?.branch_id)
  if (r) enterStore(r)
}

onMounted(async () => {
  hasMap.value = !!(await mapsKey().catch(() => ''))
  if (!hasMap.value) {
    const r = await get<{ countries: string[] }>('/signup/where').catch(() => null)
    countries.value = r?.countries ?? []
    manual.country = fromStore.value?.country_code && countries.value.includes(fromStore.value.country_code) ? fromStore.value.country_code : ''
  }
  try { people.value = (await get<{ people: HQCandidate[] }>(`/hq/${props.mid}/people`)).people } catch (e) { error.value = hqError(e) }
})
const steps = ['ls.o.step1', 'ls.o.step2', 'ls.o.step3']
</script>

<template>
  <div class="ckdesk-mask" data-testid="hq-open" @click.self="emit('close')">
    <aside class="ckdesk hq-drawer hq-open" :data-step="done ? 'done' : step">
      <div class="row between ckdesk-h"><b>{{ t('ls.o.open') }}</b><button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <ol v-if="!done" class="hq-steps">
        <li v-for="(s, i) in steps" :key="s" :class="{ on: step === i + 1, ok: step > i + 1 }"><span class="n">{{ step > i + 1 ? '✓' : i + 1 }}</span>{{ t(s) }}</li>
      </ol>

      <div v-if="done" class="hq-form stack" data-testid="hq-open-done">
        <div class="hq-done">
          <span class="mk" :style="{ background: markColor(done.branch_id) }">{{ mark(name) }}</span>
          <b>{{ t('ls.o.done', { name }) }}</b>
          <p class="small muted">{{ t('ls.o.done_d', { items: done.items, tpl: done.templates, tables: done.tables, people: done.people }) }}</p>
        </div>
        <p class="small muted">{{ t('ls.o.prep_note') }}</p>
        <div class="row between">
          <button class="btn" @click="emit('close')">{{ t('close') }}</button>
          <button class="btn primary" data-testid="hq-open-go" @click="goGuide">{{ t('ls.o.go') }}</button>
        </div>
      </div>

      <form v-else class="hq-form stack" @submit.prevent>
        <!-- 1. the details -->
        <template v-if="step === 1">
          <label class="stack">{{ t('ls.o.name') }}<input v-model="name" maxlength="40" :placeholder="t('ls.o.name_ph')" data-testid="hq-open-name" /></label>
          <div class="stack">{{ t('ls.o.place') }}
            <template v-if="hasMap">
              <button type="button" class="hq-place" data-testid="hq-open-place" @click="picking = true">
                <span v-if="place.lat != null" class="lines"><b>{{ place.name }}</b><small v-if="place.address" class="muted">{{ place.address }}</small>
                  <small v-if="regionLine" class="muted" data-testid="hq-open-region">{{ regionLine }}</small></span>
                <span v-else class="muted">{{ t('ls.o.place_pick') }}</span>
                <span class="chg">{{ place.lat != null ? t('ls.o.place_change') : '›' }}</span>
              </button>
              <input v-model="place.unit" maxlength="50" :placeholder="t('ls.o.unit')" />
            </template>
            <template v-else-if="hasMap === false">
              <select v-model="manual.country" :aria-label="t('ls.o.country')"><option value="">{{ t('ls.o.country') }}</option>
                <option v-for="c in countryList" :key="c.cc" :value="c.cc">{{ c.name }}</option></select>
              <input v-model="manual.city" maxlength="100" :placeholder="t('ls.o.city')" />
              <input v-model="manual.address" maxlength="240" :placeholder="t('ls.o.address')" />
            </template>
            <small v-if="where.currency" class="muted" data-testid="hq-open-where">{{ t('ls.o.where', { cur: where.currency, tz: where.timezone }) }}</small>
          </div>
          <div class="stack">{{ t('ls.o.phone') }}<PhoneInput ref="phoneBox" v-model="phone" v-model:ext="phoneExt" use="business" :country="countryCode || storeCountry()" :label="t('ls.o.phone')" testid="hq-open-phone" /></div>
          <div class="stack">{{ t('ls.o.modes') }}
            <div class="hq-modes">
              <label v-for="m in MODES" :key="m" class="opt"><input type="checkbox" :checked="modes.includes(m)" :data-mode="m" @change="toggle(m)" />{{ t('ls.o.m.' + m) }}</label>
            </div>
          </div>
        </template>

        <!-- 2. what to copy -->
        <template v-else-if="step === 2">
          <label class="stack">{{ t('ls.o.from') }}
            <select v-model="from" data-testid="hq-open-from">
              <option v-for="s in data.stores" :key="s.id" :value="s.id">{{ s.name }} · {{ [s.city, s.currency].filter(Boolean).join(' · ') }}</option>
            </select>
          </label>
          <div v-if="curOff" class="banner warn" data-testid="hq-open-curoff">{{ t('ls.o.cur_off', { cur: where.currency, name: fromStore?.name ?? '', from: preview?.currency ?? '' }) }}</div>
          <div class="hq-copy">
            <label class="hq-ck" :class="{ off: curOff }"><input v-model="copy.settings" type="checkbox" :disabled="curOff" data-copy="settings" />
              <span><b>{{ t('ls.o.c.settings') }}</b><small>{{ settingsLine }}</small></span></label>
            <label class="hq-ck" :class="{ off: curOff }"><input v-model="copy.items" type="checkbox" :disabled="curOff" data-copy="items" />
              <span><b>{{ t('ls.o.c.items', { name: fromStore?.name ?? '' }) }}</b><small>{{ t('ls.o.c.items_d', { n: preview?.items ?? 0 }) }}</small></span></label>
            <label class="hq-ck" :class="{ off: curOff }"><input v-model="copy.templates" type="checkbox" :disabled="curOff || copy.items" data-copy="templates" />
              <span><b>{{ t('ls.o.c.templates') }}</b><small>{{ t('ls.o.c.templates_d', { n: preview?.templates ?? 0 }) }}</small></span></label>
            <label v-if="preview?.hq_perms" class="hq-ck"><input type="checkbox" checked disabled data-copy="perms" />
              <span><b>{{ t('ls.o.c.perms') }}</b><small>{{ t('ls.o.c.perms_hq') }}</small></span></label>
            <label v-else class="hq-ck"><input v-model="copy.perms" type="checkbox" data-copy="perms" />
              <span><b>{{ t('ls.o.c.perms') }}</b><small>{{ preview?.perms_own ? t('ls.o.c.perms_own', { name: fromStore?.name ?? '' }) : t('ls.o.c.perms_def') }}</small></span></label>
            <label class="hq-ck"><input v-model="copy.tables" type="checkbox" data-copy="tables" />
              <span><b>{{ t('ls.o.c.tables') }}</b><small>{{ t('ls.o.c.tables_d', { n: preview?.tables ?? 0 }) }}</small></span></label>
          </div>
          <p class="hq-note small">{{ t('ls.o.nocopy') }}</p>
          <div v-if="data.groups.length" class="stack">{{ t('ls.o.groups') }}
            <div class="hq-modes"><label v-for="g in data.groups" :key="g.id" class="opt"><input v-model="groups" type="checkbox" :value="g.id" :data-group="g.id" />{{ g.name }}</label></div>
          </div>
          <p class="small muted">{{ t('ls.o.prep_note') }}</p>
        </template>

        <!-- 3. the people -->
        <template v-else>
          <div class="stack">{{ t('ls.o.manager') }}
            <div class="hq-modes">
              <label v-for="m in (['pick', 'new', 'none'] as const)" :key="m" class="opt"><input v-model="mgrMode" type="radio" :value="m" :data-mgr="m" />{{ t('ls.o.mgr_' + m) }}</label>
            </div>
            <select v-if="mgrMode === 'pick'" v-model="mgr" data-testid="hq-open-mgr">
              <option :value="0">—</option>
              <option v-for="p in ownAll" :key="p.user_id" :value="p.user_id">{{ p.display_name }} · {{ whereText(p) }}</option>
            </select>
            <div v-else-if="mgrMode === 'new'" class="hq-new">
              <input v-model="mgrNew.display_name" maxlength="40" :placeholder="t('ls.r.name')" data-testid="hq-open-mgr-name" />
              <input v-model="mgrNew.username" maxlength="32" autocomplete="off" :placeholder="t('ls.r.username')" data-testid="hq-open-mgr-user" />
              <input v-model="mgrNew.password" type="password" autocomplete="new-password" :placeholder="t('ls.r.password')" data-testid="hq-open-mgr-pass" />
              <PhoneInput ref="mgrPhoneBox" v-model="mgrNew.phone" :country="countryCode || storeCountry()" :label="t('ls.r.phone')" testid="hq-open-mgr-phone" />
            </div>
          </div>
          <div class="stack">{{ t('ls.o.people') }}<small class="muted hq-hint">{{ t('ls.o.people_hint') }}</small>
            <input v-model="q" type="search" :placeholder="t('ls.r.search')" :aria-label="t('ls.r.search')" />
            <div class="hq-people">
              <div v-for="p in ownPeople" :key="p.user_id" class="hq-person" :data-person="p.user_id">
                <label class="opt"><input type="checkbox" :checked="p.user_id in bring" :disabled="mgrMode === 'pick' && mgr === p.user_id" @change="pickPerson(p, ($event.target as HTMLInputElement).checked)" />
                  <span><b>{{ p.display_name }}</b><small class="muted">{{ whereText(p) }}</small></span></label>
                <select v-if="p.user_id in bring" v-model="bring[p.user_id]" :aria-label="t('ls.r.role_pick')">
                  <option v-for="r in ['manager', 'cashier', 'staff']" :key="r" :value="r">{{ t('role.' + r) }}</option>
                </select>
              </div>
            </div>
          </div>
          <p class="small muted">{{ t('ls.o.hq_note') }}</p>
        </template>

        <div v-if="error" class="banner bad" data-testid="hq-open-error">{{ error }}</div>
        <div class="row between hq-open-foot">
          <button v-if="step > 1" type="button" class="btn" @click="back">{{ t('ls.o.prev') }}</button><span v-else></span>
          <button v-if="step < 3" type="button" class="btn primary" data-testid="hq-open-next" @click="next">{{ t('ls.o.next', { s: t(steps[step]) }) }}</button>
          <button v-else type="button" class="btn primary" :disabled="busy" data-testid="hq-open-create" @click="create">{{ t('ls.o.create') }}</button>
        </div>
      </form>
    </aside>
    <div v-if="picking" class="sheet-mask hq-pick" @click.self="picking = false">
      <div class="sheet hq-sheet">
        <PlacePicker :start="start" :name="place.name" region kind="shop" @done="picked" @close="picking = false" />
      </div>
    </div>
  </div>
</template>

<style>
.hq-open { width: min(520px, 100vw); display: flex; flex-direction: column; }
.hq-steps { display: flex; gap: 6px; list-style: none; margin: 12px 16px 0; padding: 0; font-size: 13px; color: #8a7560; }
.hq-steps li { flex: 1; display: flex; align-items: center; gap: 6px; padding-bottom: 8px; border-bottom: 2px solid #eadccb; }
.hq-steps li.on { color: #a63a1f; font-weight: 600; border-color: #a63a1f; }
.hq-steps li.ok { color: #0f766e; border-color: #0f766e; }
.hq-steps .n { width: 20px; height: 20px; border-radius: 50%; display: inline-grid; place-items: center; font-size: 12px; background: #eadccb; color: #5c4632; }
.hq-steps li.on .n { background: #a63a1f; color: #fff; }
.hq-steps li.ok .n { background: #0f766e; color: #fff; }
.hq-place { width: 100%; display: flex; align-items: center; justify-content: space-between; gap: 10px; text-align: left; padding: 10px 12px; border: 1px solid #e5d6c2; border-radius: 10px; background: #fff; font-weight: 400; }
.hq-place .lines { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.hq-hint { display: block; margin-top: -2px; }
.hq-place .chg { color: #a63a1f; font-size: 13px; flex: none; }
.hq-modes { display: flex; flex-wrap: wrap; gap: 8px 16px; }
.hq-copy { display: flex; flex-direction: column; border-top: 1px solid #f0e6d8; }
.hq-ck { display: flex; gap: 10px; align-items: flex-start; padding: 10px 0; border-bottom: 1px solid #f0e6d8; font-weight: 400; cursor: pointer; }
.hq-ck input { margin-top: 3px; }
.hq-ck span { display: flex; flex-direction: column; gap: 2px; }
.hq-ck small { color: #8a7560; font-size: 12px; line-height: 1.5; }
.hq-ck.off { opacity: .55; }
.hq-note { background: #fbf3e6; border-radius: 8px; padding: 10px 12px; color: #6b5440; }
.hq-new { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.hq-people { max-height: 260px; overflow-y: auto; border: 1px solid #f0e6d8; border-radius: 10px; background: #fff; }
.hq-person { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 8px 10px; border-bottom: 1px solid #f6efe4; }
.hq-person:last-child { border-bottom: 0; }
.hq-person .opt span { display: flex; flex-direction: column; }
.hq-person small { font-size: 12px; }
.hq-drawer .hq-person select { width: auto; flex: none; }
.hq-open-foot { margin-top: 4px; }
.hq-done { display: flex; flex-direction: column; align-items: center; gap: 8px; text-align: center; padding: 20px 0 8px; }
.hq-done .mk { width: 48px; height: 48px; border-radius: 12px; display: grid; place-items: center; color: #fff; font-weight: 700; font-size: 18px; }
.hq-pick { z-index: 70; }
.hq-sheet { height: 94vh; max-height: 94vh; overflow: hidden; }
@media (max-width: 520px) { .hq-new { grid-template-columns: 1fr; } }
</style>
