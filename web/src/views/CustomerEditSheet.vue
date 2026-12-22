<script setup lang="ts">
// The customer changes their own order (docs/ORDER_EDIT_DESIGN.md §7,
// mockup 05): who to reach, where to (another saved address, or one picked
// on the map into the address book), the unit and the way, and before the
// store accepts it the note and the time. Before the store accepts the order
// a change counts at once; after, it is a request the store says yes to. The
// server works out the money (POST …/details/quote) and never names the area.
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t } from '../i18n'
import { stableKey } from '../retry'
import { splitE164 } from '../phone'
import { isPhoneCheck } from '../phoneMsg'
import { valueText } from '../orderEdit'
import { SELF_EDITS, fieldWhy } from '../orderEditCustomer'
import type { Address } from '../addresses'
import type { CustomerEdit, EditQuote, Order, Storefront } from '../types'
import AddrText from './AddrText.vue'
import PhoneInput from './PhoneInput.vue'

const AddressSheet = defineAsyncComponent(() => import('./AddressSheet.vue'))

const props = defineProps<{ order: Order; token: string }>()
const emit = defineEmits<{ close: []; saved: [o: Order, text: string] }>()
const o = props.order
const base = `/customer/orders/${props.token}`
const pickup = o.service_type === 'pickup'
// a parcel picked up at a point changes its point (GZ11); a home visit its address (GZ12)
const atPoint = o.kind === 'parcel' && pickup
const goods = o.kind === 'goods'
const home = o.kind === 'service'

const win = ref<CustomerEdit | null>(null)
const error = ref('')
const busy = ref(false)
onMounted(async () => {
  try { win.value = await get<CustomerEdit>(`${base}/details`) } catch (e) { error.value = problem(e) }
})
const why = (f: string) => win.value?.fields[f] ?? ''
const open = (f: string) => !!win.value?.mode && why(f) === ''

// the numbers are kept whole (+639171234567); a new one without its code is
// of the country of the number it replaces
const phoneNow = o.contact_phone || o.customer_phone
// (of the store's country when the order has no number that says: it was the Philippines for every store, review
// 21f1e0c F14-19)
const phoneCountry = computed(() => splitE164(phoneNow)?.country || win.value?.country || 'PH')
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null), waBox = ref<InstanceType<typeof PhoneInput>[]>([])
const IM = ['wechat', 'telegram', 'line', 'whatsapp'] as const
type Im = typeof IM[number]
const im = (k: Im) => (o[`contact_${k}`] ?? '') as string
const was = {
  customer_name: o.customer_name, phone: phoneNow,
  wechat: im('wechat'), telegram: im('telegram'), line: im('line'), whatsapp: im('whatsapp'),
  address_unit: o.address_unit, address_note: o.address_note, note: o.note, scheduled_for: o.scheduled_for ?? '',
}
const f = reactive({ ...was })

// ---- where to: a saved address ----
const chosen = ref<Address | null>(null)
const choosing = ref(false)
const shop = ref<Storefront | null>(null)
async function choose() {
  if (!shop.value && o.store) shop.value = await get<Storefront>(`/stores/${o.store.slug}`).catch(() => null)
  choosing.value = true
}
// what the panel had before another address was picked: picking the
// order's own address again puts it all back, the name and the phone too
// (review 4985cb9 F1-1: they stayed the other address's, and went with the
// change)
let before: Pick<typeof f, 'customer_name' | 'phone' | 'address_unit' | 'address_note'> | null = null
function picked(a: Address) {
  choosing.value = false
  if (a.id === win.value?.address_id && !chosen.value) return
  if (!chosen.value) before = { customer_name: f.customer_name, phone: f.phone, address_unit: f.address_unit, address_note: f.address_note }
  chosen.value = a.id === win.value?.address_id ? null : a
  // the address brings its own unit and way, and who to reach there: over what the panel had before any address was
  // picked, not over the address picked a moment ago. Picked B (Maria, her number) and then C (nobody written): the
  // order went to C with Maria's name and number (review 21f1e0c F14-6)
  Object.assign(f, before ?? { customer_name: was.customer_name, phone: was.phone, address_unit: was.address_unit, address_note: was.address_note })
  const c = chosen.value
  if (!c) {
    before = null
    return
  }
  if (open('address_unit')) f.address_unit = c.unit
  if (open('address_note')) f.address_note = c.note
  if (c.contact_name && open('customer_name')) f.customer_name = c.contact_name
  if (c.phone && open('contact_phone')) f.phone = c.phone
}
// ---- a parcel's pickup point ----
const pointNow = o.parcel?.point ?? null
const pointId = ref<number | null>(pointNow?.id ?? null)
const points = computed(() => {
  const list = [...(win.value?.points ?? [])]
  if (pointNow && !list.some(p => p.id === pointNow.id)) list.unshift(pointNow)
  return list
})
const shopPin = computed(() => {
  const b = shop.value?.branch
  return b && b.lat != null && b.lng != null ? { lat: b.lat, lng: b.lng, name: b.name, country: b.country_code } : null
})

// ---- what changed ----
const changes = computed(() => {
  const out: { field: string; from: string; to: string }[] = []
  const add = (field: string, from: string, to: string) => { if (from.trim() !== to.trim()) out.push({ field, from, to: to.trim() }) }
  add('customer_name', was.customer_name, f.customer_name)
  if (f.phone.trim() !== was.phone.trim()) out.push({ field: 'contact_phone', from: phoneNow, to: f.phone.trim() })
  for (const k of IM) add('contact_' + k, was[k], f[k])
  if (chosen.value) out.push({ field: 'address_line', from: o.address_line, to: chosen.value.place_name })
  add('address_unit', was.address_unit, f.address_unit)
  add('address_note', was.address_note, f.address_note)
  if (atPoint && pointId.value !== (pointNow?.id ?? null)) {
    out.push({ field: 'parcel_point', from: pointNow?.name ?? '', to: points.value.find(p => p.id === pointId.value)?.name ?? '' })
  }
  add('note', was.note, f.note)
  if (f.scheduled_for !== was.scheduled_for) out.push({ field: 'scheduled_for', from: was.scheduled_for, to: f.scheduled_for })
  return out
})
const changed = (field: string) => changes.value.some(c => c.field === field)
function body(): Record<string, unknown> {
  const b: Record<string, unknown> = {}
  for (const c of changes.value) {
    if (c.field === 'address_line') continue
    if (c.field === 'parcel_point') { b.point_id = pointId.value; continue }
    b[c.field] = c.to
  }
  if (chosen.value) {
    // a new address takes the unit and way shown, even where they match the old ones
    b.address_id = chosen.value.id
    if (open('address_unit')) b.address_unit = f.address_unit.trim()
    if (open('address_note')) b.address_note = f.address_note.trim()
  }
  return b
}
const slots = computed(() => {
  const list = [...(win.value?.slots ?? [])]
  if (was.scheduled_for && !list.includes(was.scheduled_for)) list.unshift(was.scheduled_for)
  return list
})

// ---- the money, as the server works it out ----
const quote = ref<EditQuote | null>(null)
const quoteError = ref('')
const quoting = ref(false)
let asked = 0
async function askQuote() {
  const n = ++asked
  if (!changes.value.length) { quote.value = null; quoteError.value = ''; return }
  quoting.value = true
  try {
    const q = await post<EditQuote>(`${base}/details/quote`, body())
    if (n !== asked) return
    quote.value = q; quoteError.value = ''
  } catch (e) {
    if (n !== asked) return
    quote.value = null; quoteError.value = problem(e)
  } finally {
    if (n === asked) quoting.value = false
  }
}
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => JSON.stringify(body()), () => {
  clearTimeout(timer)
  timer = setTimeout(askQuote, 350)
})
const cash = (v: number) => money(v, o.currency)
const m = computed(() => quote.value?.money ?? null)
const moneyLine = computed(() => {
  const x = m.value
  if (!x || x.fee_from === x.fee_to) return { fee: t(home ? 'oe.c.fee_same_home' : 'oe.c.fee_same', { fee: cash(x?.fee_to ?? o.totals.delivery_fee) }), total: t('oe.c.total', { s: cash(x?.total_to ?? o.totals.total) }) }
  return { fee: `${t(x.fee_to > x.fee_from ? 'oe.c.farther' : 'oe.c.nearer')} ${t(home ? 'oe.c.fee_move_home' : 'oe.c.fee_move', { from: cash(x.fee_from), to: cash(x.fee_to), t0: cash(x.total_from), t1: cash(x.total_to) })}`, total: '' }
})

// ---- save ----
const key = stableKey()
const ready = computed(() => !busy.value && changes.value.length > 0 && !quoting.value && !quoteError.value && (!chosen.value || !!quote.value))
async function save() {
  if (!ready.value) return
  // a number that cannot be called stops it, said under the number
  if ((changed('contact_phone') && !phoneBox.value?.check()) || (changed('contact_whatsapp') && waBox.value.some(x => !x.check()))) return
  const b = body()
  // the amount shown: another one now is refused (QUOTE_CHANGED)
  if (m.value) b.expected_total = m.value.total_to
  busy.value = true; error.value = ''
  try {
    const r = await post<Order>(`${base}/details`, b, { 'Idempotency-Key': key.for(b) })
    key.done()
    emit('saved', r, t(win.value?.mode === 'request' ? 'oe.c.sent' : 'oe.c.saved'))
  } catch (e) { error.value = problem(e) }
  busy.value = false
}
function problem(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  const d = (e.details ?? {}) as Record<string, unknown>
  if (isPhoneCheck(e.code)) { (d.field === 'contact_whatsapp' ? waBox.value[0] : phoneBox.value)?.showError(e.code, e.details); return '' }
  switch (e.code) {
    case 'PHONE_NOT_VERIFIED': return t('oe.c.e.login')
    case 'NOT_YOUR_ORDER': return t('oe.c.e.not_yours')
    case 'BELOW_MINIMUM': {
      const min = Number(d.minimum ?? 0), sub = Number(d.subtotal ?? 0)
      return t('oe.c.e.min', { min: cash(min), short: cash(Math.max(0, min - sub)) })
    }
    case 'OUT_OF_ZONE': return t('oe.c.e.out')
    case 'QUOTE_CHANGED': void askQuote(); return t('oe.c.e.changed')
    case 'NOTHING_CHANGED': return t('oe.c.nothing')
    case 'EDIT_CLOSED': return fieldWhy(String(d.why ?? ''))
    default: return e.message
  }
}
</script>

<template>
  <div class="sheet-mask" data-testid="self-edit-sheet" @click.self="!busy && emit('close')">
    <form class="sheet ce" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ t(atPoint ? 'oe.c.title_point' : pickup ? 'oe.c.title_pickup' : 'oe.c.title') }}</h2>
        <button type="button" class="btn link" :disabled="busy" data-testid="self-edit-close" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="sheet-body stack">
        <div v-if="win && !win.mode" class="banner warn" data-testid="self-edit-closed">{{ fieldWhy(win.why ?? '') }}</div>
        <template v-if="win?.mode">
          <div class="ce-tip" data-testid="self-edit-mode" :data-mode="win.mode">{{ win.mode === 'direct'
            ? t(goods ? 'oe.c.direct' : 'oe.c.direct_now', { max: SELF_EDITS, n: win.left }) : t('oe.c.request', { m: win.confirm_minutes, max: SELF_EDITS, n: win.left }) }}</div>
          <div class="ce-two">
            <label class="ce-f" :class="{ chg: changed('customer_name') }"><span>{{ t(atPoint ? 'oe.c.name_point' : pickup ? 'oe.c.name_pickup' : goods || o.kind === 'parcel' ? 'oe.c.name' : 'oe.c.name_home') }}</span>
              <input v-model="f.customer_name" maxlength="80" :disabled="!open('customer_name')" data-testid="self-edit-name" /></label>
            <div class="ce-f" :class="{ chg: changed('contact_phone') }"><span>{{ t('oe.c.phone') }}</span>
              <PhoneInput ref="phoneBox" v-model="f.phone" class="ce-phone" required :country="phoneCountry" :label="t('oe.c.phone')" :disabled="!open('contact_phone')" testid="self-edit-phone" /></div>
          </div>
          <component :is="k === 'whatsapp' ? 'div' : 'label'" v-for="k in IM.filter(k => win!.contact_fields.includes(k))" :key="k" class="ce-f" :class="{ chg: changed('contact_' + k) }">
            <span>{{ t('ad.f.' + k) }}</span>
            <PhoneInput v-if="k === 'whatsapp'" ref="waBox" v-model="f.whatsapp" class="ce-phone" use="whatsapp" :country="phoneCountry" :label="t('ad.f.whatsapp')"
              :disabled="!open('contact_whatsapp')" testid="self-edit-whatsapp" />
            <input v-else v-model="f[k]" maxlength="100" :disabled="!open('contact_' + k)" :data-testid="'self-edit-' + k" /></component>

          <label v-if="atPoint" class="ce-f" :class="{ chg: changed('parcel_point') }"><span>{{ t('oe.c.point') }}</span>
            <select v-model="pointId" :disabled="!open('parcel_point')" data-testid="self-edit-point">
              <option v-for="p in points" :key="p.id" :value="p.id">{{ p.name }}<template v-if="p.address"> · {{ p.address }}</template></option>
            </select>
            <small v-if="why('parcel_point')" class="why" data-testid="self-edit-why-point">{{ fieldWhy(why('parcel_point')) }}</small></label>

          <template v-if="!pickup">
            <div class="ce-f" :class="{ chg: !!chosen }"><span>{{ t(o.service_type === 'home' ? 'oe.c.home' : 'oe.c.where') }}</span>
              <div class="ce-where" data-testid="self-edit-where">
                <div class="grow"><b v-if="chosen">{{ chosen.place_name }}</b><AddrText v-else :o="o" />
                  <small v-if="open('address_line')">{{ t('oe.c.where_hint') }}</small>
                  <small v-else class="why" data-testid="self-edit-why-address">{{ fieldWhy(why('address_line')) }}</small></div>
                <button v-if="open('address_line')" type="button" class="ce-swap" data-testid="self-edit-swap" @click="choose">{{ t('oe.c.swap') }}</button>
              </div></div>
            <div class="ce-two">
              <label class="ce-f" :class="{ chg: changed('address_unit') }"><span>{{ t('oe.c.unit') }}<i v-if="changed('address_unit') && was.address_unit">{{ t('oe.c.was', { s: was.address_unit }) }}</i></span>
                <input v-model="f.address_unit" maxlength="100" :disabled="!open('address_unit')" data-testid="self-edit-unit" /></label>
              <label class="ce-f" :class="{ chg: changed('address_note') }"><span>{{ t('oe.c.way') }}</span>
                <input v-model="f.address_note" maxlength="300" :disabled="!open('address_note')" data-testid="self-edit-way" /></label>
            </div>
          </template>

          <label v-if="goods" class="ce-f" :class="{ chg: changed('note') }"><span>{{ t('oe.c.note') }}</span>
            <input v-model="f.note" maxlength="300" :placeholder="t('oe.c.note_ph')" :disabled="!open('note')" data-testid="self-edit-note" />
            <small v-if="why('note')" class="why">{{ fieldWhy(why('note')) }}</small></label>
          <label v-if="goods && open('scheduled_for') && (slots.length || was.scheduled_for)" class="ce-f" :class="{ chg: changed('scheduled_for') }">
            <span>{{ t(pickup ? 'oe.c.time_pickup' : 'oe.c.time') }}<i v-if="changed('scheduled_for')">{{ t('oe.c.was', { s: valueText('scheduled_for', was.scheduled_for, o.timezone) }) }}</i></span>
            <select v-model="f.scheduled_for" data-testid="self-edit-time">
              <option value="">{{ t('oe.c.asap') }}</option>
              <option v-for="s in slots" :key="s" :value="s">{{ valueText('scheduled_for', s, o.timezone) }}</option>
            </select></label>

          <div v-if="quoteError" class="banner bad small" data-testid="self-edit-money-error">{{ quoteError }}</div>
          <div v-else-if="!pickup" class="ce-money" data-testid="self-edit-money"><span :class="{ moves: m && m.fee_from !== m.fee_to }">{{ moneyLine.fee }}</span><span>{{ moneyLine.total }}</span></div>
          <div v-if="m && m.credit_back > 0" class="small" data-testid="self-edit-credit">{{ t('oe.c.credit_back', { s: cash(m.credit_back) }) }}</div>
        </template>
        <div v-else-if="!win && !error" class="muted">{{ t('loading') }}</div>
        <div v-if="error" class="banner bad" data-testid="self-edit-error">{{ error }}</div>
      </div>
      <div v-if="win?.mode" class="sheet-foot"><button class="btn primary block" :disabled="!ready" data-testid="self-edit-save">{{ t(win.mode === 'request' ? 'oe.c.send' : 'oe.c.save') }}</button></div>
    </form>
    <AddressSheet v-if="choosing && o.store" :slug="o.store.slug" :currency="o.currency" :selected="chosen?.id ?? win?.address_id ?? null" :shop="shopPin"
      :country="shop?.branch.country_code" :fields="win?.contact_fields" @select="picked" @close="choosing = false" />
  </div>
</template>

<style scoped>
.ce-tip { background: var(--gold-soft); border-radius: 10px; padding: 10px 12px; font-size: 14px; }
.ce-two { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr); gap: 10px; }
.ce-f { display: grid; gap: 4px; min-width: 0; }
.ce-f > span:first-child { font-size: 13px; color: var(--muted); }
.ce-f > span i { font-style: normal; color: #b4561c; margin-inline-start: 6px; }
.ce-f.chg input, .ce-f.chg select, .ce-f.chg .ce-where { background: #fff7e3; border-color: #e2b45a; }
.ce-f .why { font-size: 12px; color: var(--muted); }
.ce-f.chg .ce-phone :deep(.pi-row) { background: #fff7e3; border-color: #e2b45a; }
.ce-phone :deep(.pi-row input) { border: 0; background: none; padding: 0; }
.ce-where { display: flex; align-items: center; gap: 10px; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; background: #fff; }
.ce-where .grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.ce-where b { font-weight: 600; overflow-wrap: anywhere; }
.ce-where small { font-size: 12px; color: var(--muted); }
.ce-swap { flex: none; border: 1px solid var(--red); background: #fff; color: var(--red); border-radius: 8px; padding: 4px 12px; cursor: pointer; }
.ce-money { display: flex; justify-content: space-between; gap: 10px; font-size: 13px; color: var(--muted); }
.ce-money .moves { color: var(--ink); }
</style>
