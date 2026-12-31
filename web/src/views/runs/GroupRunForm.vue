<script setup lang="ts">
// Starting or changing a group order (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// §5 SJ1–SJ12, §8.1 SJ42, mockup 01): first how it is collected, where and
// when, then the fee each pays, when it goes ahead, how many it takes, what
// it sells and how it is paid. Once someone ordered only the line, more
// goods, larger limits and a later deadline change (SJ12): the rest is shown
// but locked, and the server says so too.
// The groups it is sent to come with the group cards (第三批下).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, newKey } from '../../api'
import { money, t, toMajor, toMinor } from '../../i18n'
import { session } from '../../session'
import { brandsHere, multiBrand } from '../../brands'
import { addDays, atZone, dayLabel, dayOf, hm, todayIn } from '../../service'
import type { DeliveryTerms } from '../../addresses'
import type { Picked } from '../../picked'
import type { Branch, GoodName, GoodNames } from '../../types'
import { codeName, editRun, getRun, payCodes, runError, runGoods, runOrders, runTitle, startRun, type GroupRun, type GroupRunIn, type PayCode, type RunMode } from '../../groupRuns'
import { storeURL } from '../../site'
import { listPlaces, type RunPlace } from '../../runPlaces'
import '../../officeStrings'
import PlaceDesk from '../PlaceDesk.vue'

const props = defineProps<{ id?: string }>()
const bid = session.branchId!
const router = useRouter(), route = useRoute()
const editing = computed(() => !!props.id)

const branch = ref<Branch | null>(null)
const goods = ref<GoodName[]>([])
const codes = ref<PayCode[]>([])
const was = ref<GroupRun | null>(null)
const locked = ref(false)
const error = ref(''), busy = ref(false)
const key = newKey()
const tz = computed(() => branch.value?.timezone ?? 'Asia/Manila')
const cur = computed(() => branch.value?.currency ?? '')

const brands = computed(() => brandsHere().filter(b => b.active))
const f = reactive({
  brand: 0, mode: 'drop' as RunMode,
  lat: null as number | null, lng: null as number | null, line: '', name: '', shelf: '',
  day: '', time: '', cday: '', ctime: '', closesTouched: false,
  fee: 0, min: 0, need: 'none' as 'none' | 'orders' | 'amount', needOrders: 5, needAmount: 0, max: '' as number | '',
  some: false, items: [] as { item_id: number; name: string; cap: number | '' }[],
  note: '', onPage: false, pay: 'any' as 'any' | 'first', wait: 15,
  // a saved place (SJ32): its name, point and shelf are the place's; its watchers may be told
  place: 0, tell: true,
})
const places = ref<RunPlace[]>([])
// what the brand sells; null when it could not be read, and nothing is left out
const sold = ref<Set<number> | null>(null)
const dropped = ref(0)
async function readSold(brand: number) {
  sold.value = null
  const ids = await runGoods(bid, brand).catch(() => null)
  if (ids && f.brand === brand) sold.value = new Set(ids)
}
// another brand: the saved place was the other's, and so may be the goods
// (review d70f746 F19-7, F19-22)
async function newBrand() {
  if (f.place) { Object.assign(f, { place: 0, lat: null, lng: null, line: '', name: '', shelf: '' }); terms.value = null }
  dropped.value = 0
  await readSold(f.brand)
  const ids = sold.value
  if (!ids) return
  const n = f.items.length
  f.items = f.items.filter(i => ids.has(i.item_id))
  dropped.value = n - f.items.length
}
const myPlaces = computed(() => places.value.filter(p => p.brand_id === f.brand))
const place = computed(() => myPlaces.value.find(p => p.id === f.place) ?? null)
function usePlace(id: number) {
  f.place = id
  const p = place.value
  if (!p) return
  Object.assign(f, { lat: p.lat, lng: p.lng, line: p.line, name: p.name, shelf: p.shelf, tell: p.watchers > 0 })
  terms.value = null
}
const terms = ref<DeliveryTerms | null>(null)
const picking = ref(false)
const ways = computed(() => codes.value.filter(c => c.file_id))

// the first time it can be for: the next half hour at least 90 minutes away
function firstSlot(): { day: string; time: string } {
  const at = new Date(Date.now() + 90 * 60000)
  at.setMinutes(at.getMinutes() < 30 ? 30 : 60, 0, 0)
  const iso = at.toISOString()
  return { day: dayOf(iso, tz.value), time: hm(iso, tz.value) }
}
const serveIso = computed(() => f.day && f.time ? atZone(f.day, f.time, tz.value) : '')
// the deadline follows the time (an hour before) until the store sets it
watch(serveIso, iso => {
  if (!iso || f.closesTouched) return
  const c = new Date(new Date(iso).getTime() - 60 * 60000).toISOString()
  f.cday = dayOf(c, tz.value); f.ctime = hm(c, tz.value)
})
const days = computed(() => {
  const d0 = todayIn(tz.value)
  const list = Array.from({ length: 8 }, (_, i) => addDays(d0, i))
  return f.day && !list.includes(f.day) ? [f.day, ...list] : list
})
// the day before, or the day itself; and the one it has, which may be earlier
// than both: a run put off keeps its deadline (review bea0966 F18+F19-1)
const near = computed(() => f.day ? [addDays(f.day, -1), f.day].filter(d => d >= todayIn(tz.value)) : [])
const cdays = computed(() => {
  const own = was.value ? dayOf(was.value.closes_at, tz.value) : ''
  return [...new Set([own, f.cday, ...near.value])].filter(d => d && (!f.day || d <= f.day)).sort()
})
// a deadline set by hand stays with the day moved: on the same day, or the
// day before, whichever it was. Its own day was no longer in the list, and
// the box was empty while the old one was sent (review d70f746 F19-8). The
// form being filled moves nothing: opened to change the note, a run put off
// took three days more of orders.
watch(() => f.day, (d, old) => {
  if (!d || !old || near.value.includes(f.cday)) return
  const eve = addDays(d, -1)
  if (f.cday === addDays(old, -1) && near.value.includes(eve)) f.cday = eve
  else if (f.cday === old || f.cday === addDays(old, -1) || f.cday > d) f.cday = d
})

onMounted(async () => {
  try {
    const [m, g] = await Promise.all([get<{ branch: Branch }>(`/merchant/branches/${bid}/setup`), get<{ categories: GoodNames[] }>(`/merchant/branches/${bid}/good-names`)])
    branch.value = m.branch
    goods.value = g.categories.flatMap(c => c.items).filter(i => i.published)
    void payCodes(bid).then(c => { codes.value = c }).catch(() => null)
    places.value = await listPlaces(bid).catch(() => [])
    if (props.id) {
      const r = await getRun(bid, Number(props.id))
      was.value = r
      locked.value = (await runOrders(bid, r.id)).length > 0
      Object.assign(f, {
        brand: r.brand_id, mode: r.mode, lat: r.place_lat, lng: r.place_lng, line: r.place_line, name: r.place_name, shelf: r.place_shelf,
        day: dayOf(r.serve_at, tz.value), time: hm(r.serve_at, tz.value), cday: dayOf(r.closes_at, tz.value), ctime: hm(r.closes_at, tz.value), closesTouched: true,
        fee: toMajor(r.fee), min: toMajor(r.min_order), need: r.need_orders != null ? 'orders' : r.need_amount != null ? 'amount' : 'none',
        needOrders: r.need_orders ?? 5, needAmount: r.need_amount != null ? toMajor(r.need_amount) : 0, max: r.max_orders ?? '',
        some: r.items.length > 0, items: r.items.map(i => ({ item_id: i.item_id, name: i.name, cap: i.cap ?? '' })),
        note: r.note, onPage: r.on_page, pay: r.pay, wait: r.wait_minutes, place: r.place_id ?? 0, tell: false,
      })
    } else {
      const s = firstSlot()
      f.brand = (brands.value.find(b => b.delivery) ?? brands.value[0])?.id ?? 0
      if (!m.branch.delivery_enabled && m.branch.pickup_enabled) f.mode = 'pickup'
      f.day = s.day; f.time = s.time
      // started from a saved place
      const want = places.value.find(p => p.id === Number(route.query.place))
      if (want) { f.brand = want.brand_id; f.mode = 'drop'; usePlace(want.id) }
    }
    void readSold(f.brand)
  } catch (e) { error.value = runError(e) }
})

// the place, picked on the map (the store's own picker, with what delivery there usually costs)
function placed(p: Picked, tm: DeliveryTerms | null) {
  f.lat = p.lat; f.lng = p.lng; f.line = p.address || p.name
  if (!f.name.trim()) f.name = (p.name || p.address).slice(0, 30)
  terms.value = tm; picking.value = false; f.place = 0
}

// what it sells: everything, or only these, each perhaps with a limit
const q = ref('')
const found = computed(() => {
  const w = q.value.trim().toLowerCase()
  const had = new Set(f.items.map(i => i.item_id))
  return goods.value.filter(i => !had.has(i.id) && (!sold.value || sold.value.has(i.id)) && (!w || i.name.toLowerCase().includes(w) || i.name_en.toLowerCase().includes(w))).slice(0, 8)
})
const lockedItem = (id: number) => locked.value && !!was.value?.items.some(i => i.item_id === id)
function addItem(i: GoodName) { f.items.push({ item_id: i.id, name: i.name, cap: '' }); q.value = '' }
function dropItem(id: number) { f.items = f.items.filter(i => i.item_id !== id) }
const picture = computed(() => {
  const first = f.some ? f.items[0] : null
  return first ? goods.value.find(i => i.id === first.item_id)?.image_url ?? '' : ''
})

const input = computed<GroupRunIn>(() => ({
  brand_id: f.brand, mode: f.mode, place_name: f.name.trim(), place_line: f.line, place_lat: f.lat, place_lng: f.lng, place_shelf: f.shelf.trim(),
  serve_at: serveIso.value, closes_at: f.cday && f.ctime ? atZone(f.cday, f.ctime, tz.value) : null,
  fee: f.mode === 'drop' ? toMinor(f.fee) : 0, min_order: f.mode === 'own' ? 0 : toMinor(f.min),
  need_orders: f.need === 'orders' ? Number(f.needOrders) : null, need_amount: f.need === 'amount' ? toMinor(f.needAmount) : null,
  max_orders: f.max === '' ? null : Number(f.max),
  items: f.some ? f.items.map(i => ({ item_id: i.item_id, cap: i.cap === '' ? null : Number(i.cap) })) : [],
  note: f.note.trim(), on_page: f.onPage, wait_minutes: f.wait, pay: f.pay,
  place_id: f.mode === 'drop' ? f.place : 0, tell: f.mode === 'drop' && !!f.place && f.tell,
}))
// the card customers see, as it will look
const shown = computed(() => ({
  title: input.value.serve_at ? runTitle({ mode: f.mode, place_name: f.name.trim() || '…', serve_at: input.value.serve_at, timezone: tz.value }) : '',
  closes: f.ctime ? t('gr.closes', { t: f.ctime }) : '',
}))

async function submit() {
  error.value = ''
  if (f.mode === 'drop' && (f.lat == null || !f.name.trim())) { error.value = t('gr.f.place_need'); return }
  if (f.some && !f.items.length) { error.value = t('gr.f.items_need'); return }
  busy.value = true
  try {
    const r = editing.value ? await editRun(bid, Number(props.id), input.value) : await startRun(bid, input.value, key)
    await router.push({ path: '/merchant/group-runs', query: editing.value ? { id: String(r.id) } : { id: String(r.id), share: '1' } })
  } catch (e) { error.value = runError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page grf" data-testid="group-run-form">
    <div class="ox-head">
      <div><h1>{{ t('gr.nav') }}</h1><p class="ox-sub">{{ t('gr.sub') }}</p></div>
    </div>
    <div class="grf-cols">
      <form class="ox-panel grf-form" @submit.prevent="submit">
        <p class="small muted grf-crumb"><router-link to="/merchant/group-runs">{{ t('gr.nav') }}</router-link> / {{ editing ? t('gr.f.edit') : t('gr.f.new') }}</p>
        <div v-if="locked" class="ox-tip small" data-testid="grf-locked">{{ t('gr.f.locked') }}</div>
        <fieldset :disabled="locked" class="grf-fs">
          <div class="grf-row"><span class="l">{{ t('gr.f.mode') }}</span>
            <div class="grf-seg">
              <button v-for="m in (['drop', 'pickup', 'own'] as const)" :key="m" type="button" :class="{ on: f.mode === m }" :data-testid="'grf-mode-' + m"
                :disabled="m === 'pickup' ? !branch?.pickup_enabled : !branch?.delivery_enabled" @click="f.mode = m">
                {{ t('gr.m.' + m) }}<small>{{ t('gr.m.' + m + '_h') }}</small></button>
            </div></div>
          <div v-if="multiBrand() && !editing" class="grf-row"><span class="l">{{ t('gr.f.brand') }}</span>
            <select v-model.number="f.brand" data-testid="grf-brand" @change="newBrand"><option v-for="b in brands" :key="b.id" :value="b.id">{{ b.name }}</option></select></div>
          <div v-if="f.mode === 'drop'" class="grf-row"><span class="l">{{ t('gr.f.place') }} *</span>
            <div class="grf-place">
              <select v-if="myPlaces.length" :value="f.place" data-testid="grf-places" @change="usePlace(Number(($event.target as HTMLSelectElement).value))">
                <option :value="0">{{ t('gp.from_map') }}</option>
                <option v-for="p in myPlaces" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
              <button v-if="!place" type="button" class="btn small" data-testid="grf-pick" @click="picking = true">📍 {{ f.lat == null ? t('gr.f.pick') : t('gr.f.repick') }}</button>
              <span v-if="f.line" class="small muted" data-testid="grf-line">{{ f.line }}</span>
              <input v-model="f.name" maxlength="30" :placeholder="t('gr.f.place_name_ph')" :readonly="!!place" data-testid="grf-name" />
              <small class="muted">{{ t('gr.f.place_name') }}</small>
              <input v-model="f.shelf" maxlength="50" :placeholder="t('gr.f.shelf_ph')" :readonly="!!place" data-testid="grf-shelf" />
              <small class="muted">{{ t('gr.f.shelf') }}</small>
              <label v-if="place && !editing" class="check" data-testid="grf-tell-row"><input v-model="f.tell" type="checkbox" data-testid="grf-tell" /> {{ t('gp.tell', { n: place.watchers }) }}</label>
              <small v-if="terms" :class="terms.deliverable ? 'ok' : 'warn'" data-testid="grf-terms">{{ terms.deliverable
                ? t('gr.f.terms_in', { fee: money(terms.fee, cur), min: money(terms.min_order, cur) }) : t('gr.f.terms_out') }}</small>
            </div></div>
          <div class="grf-row"><span class="l">{{ f.mode === 'pickup' ? t('gr.f.serve_pickup') : t('gr.f.serve') }} *</span>
            <div class="row grf-when">
              <select v-model="f.day" data-testid="grf-day"><option v-for="d in days" :key="d" :value="d">{{ dayLabel(d) }}</option></select>
              <input v-model="f.time" type="time" required data-testid="grf-time" />
            </div></div>
        </fieldset>
        <div class="grf-row"><span class="l">{{ t('gr.f.closes') }}</span>
          <div><div class="row grf-when">
            <select v-model="f.cday" data-testid="grf-cday" @change="f.closesTouched = true"><option v-for="d in cdays" :key="d" :value="d">{{ dayLabel(d) }}</option></select>
            <input v-model="f.ctime" type="time" required data-testid="grf-ctime" @input="f.closesTouched = true" />
          </div><small class="muted">{{ t('gr.f.closes_h') }}</small></div></div>
        <fieldset :disabled="locked" class="grf-fs">
          <div v-if="f.mode === 'drop'" class="grf-row"><span class="l">{{ t('gr.f.fee') }}</span>
            <div><input v-model.number="f.fee" type="number" min="0" step="0.01" class="grf-num" data-testid="grf-fee" />
              <small class="muted">{{ t('gr.f.fee_h') }}<template v-if="terms?.deliverable"> · {{ t('gr.f.fee_usual', { fee: money(terms.fee, cur) }) }}</template></small></div></div>
          <div v-if="f.mode !== 'own'" class="grf-row"><span class="l">{{ t('gr.f.min') }}</span>
            <div><input v-model.number="f.min" type="number" min="0" step="0.01" class="grf-num" data-testid="grf-min" /> <small class="muted">{{ t('gr.f.min_h') }}</small></div></div>
          <div class="grf-row"><span class="l">{{ t('gr.f.need') }}</span>
            <div>
              <div class="grf-seg small">
                <button v-for="n in (['none', 'orders', 'amount'] as const)" :key="n" type="button" :class="{ on: f.need === n }" :data-testid="'grf-need-' + n" @click="f.need = n">{{ t('gr.f.need_' + n) }}</button>
              </div>
              <input v-if="f.need === 'orders'" v-model.number="f.needOrders" type="number" min="2" max="200" class="grf-num" data-testid="grf-need-n" />
              <input v-else-if="f.need === 'amount'" v-model.number="f.needAmount" type="number" min="0" step="0.01" class="grf-num" data-testid="grf-need-amount" />
              <small v-if="f.need !== 'none'" class="warn">{{ t('gr.f.need_h') }}</small>
            </div></div>
        </fieldset>
        <div class="grf-row"><span class="l">{{ t('gr.f.max') }}</span>
          <div><input v-model="f.max" type="number" min="1" max="999" class="grf-num" data-testid="grf-max" /> <small class="muted">{{ t('gr.f.max_h') }}</small></div></div>
        <div class="grf-row"><span class="l">{{ t('gr.f.items') }}</span>
          <div>
            <div class="grf-seg small">
              <button type="button" :class="{ on: !f.some }" :disabled="locked && !!was?.items.length" data-testid="grf-all" @click="f.some = false">{{ t('gr.f.items_all') }}</button>
              <button type="button" :class="{ on: f.some }" :disabled="locked && !was?.items.length" data-testid="grf-some" @click="f.some = true">{{ t('gr.f.items_some') }}</button>
            </div>
            <small class="muted">{{ t('gr.f.items_h') }}</small>
            <div v-if="f.some" class="grf-items">
              <div v-for="i in f.items" :key="i.item_id" class="grf-item" data-testid="grf-item">
                <span class="grow">{{ i.name }}</span>
                <label class="small">{{ t('gr.f.cap') }} <input v-model="i.cap" type="number" min="1" max="9999" :placeholder="t('gr.f.cap_none')" class="grf-cap" /></label>
                <button v-if="!lockedItem(i.item_id)" type="button" class="btn link small" @click="dropItem(i.item_id)">✕</button>
              </div>
              <small v-if="dropped" class="warn" data-testid="grf-items-off">{{ t('gr.f.items_off', { n: dropped }) }}</small>
              <input v-model="q" :placeholder="t('gr.f.items_search')" data-testid="grf-item-q" />
              <div v-if="q || !f.items.length" class="grf-found">
                <button v-for="i in found" :key="i.id" type="button" class="grf-pickitem" data-testid="grf-item-add" @click="addItem(i)">+ {{ i.name }} <small class="muted">{{ money(i.price, cur) }}</small></button>
              </div>
            </div>
          </div></div>
        <div class="grf-row"><span class="l">{{ t('gr.f.note') }}</span>
          <textarea v-model="f.note" rows="2" maxlength="100" :placeholder="t('gr.f.note_ph')" data-testid="grf-note"></textarea></div>
        <fieldset :disabled="locked" class="grf-fs">
          <div class="grf-row"><span class="l">{{ t('gr.f.pay') }}</span>
            <div class="grf-pay">
              <label class="check"><input v-model="f.pay" type="radio" value="any" data-testid="grf-pay-any" /> <b>{{ t('gr.f.pay_any') }}</b> <small class="muted">{{ t('gr.f.pay_any_h') }}</small></label>
              <label class="check"><input v-model="f.pay" type="radio" value="first" :disabled="!ways.length" data-testid="grf-pay-first" /> <b>{{ t('gr.f.pay_first') }}</b> <small class="muted">{{ t('gr.f.pay_first_h') }}</small></label>
              <small v-if="!ways.length" class="warn" data-testid="grf-no-codes">{{ t('gr.f.no_codes') }} <router-link to="/merchant/settings#set-paycodes">{{ t('gr.f.to_codes') }} ›</router-link></small>
              <small v-else-if="f.pay === 'first'" class="muted">{{ t('gr.f.codes', { s: ways.map(codeName).join('、') }) }}</small>
            </div></div>
        </fieldset>
        <div class="grf-row"><span class="l"></span>
          <label class="check"><input v-model="f.onPage" type="checkbox" data-testid="grf-on-page" /> {{ t('gr.f.on_page') }} <small class="muted">{{ t('gr.f.on_page_h') }}</small></label></div>
        <div v-if="error" class="banner bad" data-testid="grf-error">{{ error }}</div>
        <div class="grf-go">
          <router-link class="btn" :to="editing ? `/merchant/group-runs?id=${props.id}` : '/merchant/group-runs'">{{ t('gr.back') }}</router-link>
          <button class="btn primary" :disabled="busy || !branch" data-testid="grf-go">{{ editing ? t('gr.f.save') : t('gr.f.go') }}</button>
        </div>
      </form>

      <aside class="grf-side">
        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('gr.f.preview') }}</h2></div>
          <div class="grf-card" data-testid="grf-card">
            <div class="grf-card-pic" :style="picture ? { backgroundImage: `url(${picture})` } : {}"><span>{{ t('gr.ps.tag') }}</span></div>
            <div class="grf-card-b">
              <b class="grf-card-t">{{ shown.title }}</b>
              <small class="grf-card-c">⏱ {{ shown.closes }}</small>
              <small v-if="f.mode === 'drop'">{{ t('gr.fee_each', { s: money(toMinor(f.fee), cur) }) }}</small>
              <div class="row between"><small class="muted">{{ f.max !== '' ? t('gr.f.card_room', { n: 0, m: f.max }) : t('gr.f.card_n', { n: 0 }) }}</small>
                <span class="grf-card-go">{{ t('gr.f.card_more') }}</span></div>
            </div>
          </div>
          <p v-if="f.note" class="small grf-card-note">“{{ f.note }}”</p>
        </div>
        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('gr.f.after') }}</h2></div>
          <dl class="ox-kv small">
            <dt>{{ t('gr.f.after_link') }}</dt><dd dir="ltr">{{ was ? `${storeURL({ store_no: was.store_no, slug: was.slug })}/go/${was.code}` : t('gr.f.after_link_v', { s: branch ? storeURL(branch) : '' }) }}</dd>
            <dt>{{ t('gr.f.after_poster') }}</dt><dd>{{ t('gr.f.after_poster_v') }}</dd>
            <dt>{{ t('gr.f.after_who') }}</dt><dd>{{ t('gr.f.after_who_v') }}</dd>
          </dl>
        </div>
      </aside>
    </div>

    <div v-if="picking && branch" class="sheet-mask" @click.self="picking = false">
      <div class="sheet tall grf-map">
        <PlaceDesk :slug="branch.slug" :currency="branch.currency" :start="f.lat != null && f.lng != null ? { lat: f.lat, lng: f.lng } : null" :name="f.line" keepable
          :shop="branch.lat != null && branch.lng != null ? { lat: branch.lat, lng: branch.lng, name: branch.name } : null"
          @done="placed" @close="picking = false" />
      </div>
    </div>
  </div>
  </div>
</template>

<style scoped>
.grf-cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 14px; align-items: start; }
.grf-crumb { margin: 0 0 10px; }
.grf-form { display: grid; gap: 14px; }
.grf-fs { border: 0; margin: 0; padding: 0; display: grid; gap: 14px; min-width: 0; }
.grf-row { display: grid; grid-template-columns: 110px minmax(0, 1fr); gap: 10px; align-items: start; }
.grf-row > .l { color: #6f5a4b; padding-top: 7px; }
.grf-row small { display: block; margin-top: 4px; }
.grf-row small.ok { color: #2f7a2a; } .grf-row small.warn { color: #a15c07; }
.grf-seg { display: inline-flex; flex-wrap: wrap; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
.grf-seg button { border: 0; border-inline-end: 1px solid var(--line); background: #fff; padding: 8px 14px; font: inherit; cursor: pointer; text-align: start; color: #4a382c; }
.grf-seg button:last-child { border-inline-end: 0; }
.grf-seg button small { display: block; margin: 0; font-size: 11.5px; color: var(--muted); }
.grf-seg button.on { background: #fdf0ea; color: var(--brand); font-weight: 600; box-shadow: inset 0 0 0 1.5px var(--brand); }
.grf-seg button:disabled { opacity: .45; cursor: not-allowed; }
.grf-seg.small button { padding: 6px 12px; }
.grf-place { display: grid; gap: 6px; max-width: 460px; }
.grf-place .btn { justify-self: start; }
.grf-place small { margin: -2px 0 2px; }
.grf-when { gap: 8px; flex-wrap: wrap; }
.grf-num { width: 120px; }
.grf-items { display: grid; gap: 6px; margin-top: 8px; max-width: 460px; }
.grf-item { display: flex; align-items: center; gap: 8px; padding: 6px 10px; border: 1px solid var(--line); border-radius: 8px; background: #fff; }
.grf-cap { width: 80px; margin-inline-start: 4px; }
.grf-found { display: flex; flex-wrap: wrap; gap: 6px; }
.grf-pickitem { border: 1px dashed #d8c7b3; background: #fffaf3; border-radius: 8px; padding: 5px 10px; font: inherit; cursor: pointer; }
.grf-pay { display: grid; gap: 6px; }
.grf-pay small { margin: 0; }
.grf-go { display: flex; justify-content: flex-end; gap: 10px; }
.grf-side { display: grid; gap: 14px; position: sticky; top: 14px; }
.grf-card { border: 1px solid var(--line); border-radius: 14px; overflow: hidden; background: #fff; box-shadow: 0 2px 10px rgba(60, 30, 10, .06); }
.grf-card-pic { height: 120px; background: linear-gradient(135deg, #b6412f, #7c1f15) center / cover; position: relative; }
.grf-card-pic span { position: absolute; top: 8px; inset-inline-start: 8px; background: rgba(160, 44, 32, .92); color: #fff; font-size: 11.5px; font-weight: 700; padding: 2px 8px; border-radius: 6px; }
.grf-card-b { padding: 10px 12px; display: grid; gap: 4px; }
.grf-card-t { font-size: 16px; color: #2f1810; }
.grf-card-c { color: var(--brand); }
.grf-card-go { background: var(--brand); color: #fff; border-radius: 999px; padding: 5px 14px; font-weight: 700; font-size: 13px; }
.grf-card-note { margin: 8px 0 0; color: #6f5a4b; }
.grf-map { max-width: 720px; height: min(86vh, 760px); }
@media (max-width: 980px) {
  .grf-cols { grid-template-columns: 1fr; }
  .grf-side { position: static; }
  .grf-row { grid-template-columns: 1fr; gap: 4px; }
  .grf-row > .l { padding: 0; }
}
</style>
