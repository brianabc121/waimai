<script setup lang="ts">
// 开放接口 › 外卖平台接入 (docs/OPEN_API_DESIGN.md §5.4, §7.5, §7.6, mockup
// 05): the store's shops on the delivery platforms and who pushes for them;
// a binding code for a platform to connect with (two-step sign-in and the
// password again, shown once, 30 minutes); the orders pushed lately with
// what the platform said they came to; the platform's items we did not know,
// matched to ours once (their stock taken then), and the numbers known.
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { ApiError, del, get, post, put } from '../../api'
import { money, t, whenText } from '../../i18n'
import { tick } from '../../tick'
import './platformStrings'

interface Binding {
  brand_id: number; brand_name: string; platform_id: number; platform_name: string; enabled: boolean; shop_ref: string
  partner_id: number | null; partner_name: string; accept_mode: string; bound_at: string | null; code_until: string | null
  // the platform may push orders the store delivers itself (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.4)
  store_delivery: boolean
}
interface Push {
  order_id: number; public_no: string; platform: string; brand: string; platform_order_no: string; shop_ref: string; platform_paid: number
  our_total: number; difference: number; amount_check: string; unmatched_lines: number; deducted: number; credited?: number; status: string; currency: string; created_at: string
}
interface Unmatched {
  brand_id: number; brand: string; platform_id: number; platform: string; ref: string; code: string; name: string; unit_price: number
  lines: number; qty: number; orders: number; last_at: string
}
interface ItemMap { brand_id: number; brand: string; platform_id: number; platform: string; ref: string; item_id: number; item: string; code: string; by: string; created_at: string }
interface Good { id: number; name: string; code: string }

const props = defineProps<{ bid: number; twoStep: boolean; currency: string }>()
const error = ref(''), notice = ref('')
const m = (v: number, cur = props.currency) => money(v, cur)
const errText = (e: unknown) => e instanceof ApiError && e.code === 'TWO_STEP_REQUIRED' ? t('oa.ts_need') : (e as Error).message

// ---- the shops ----
const shops = ref<Binding[]>([]), loaded = ref(false)
async function loadShops() {
  try { shops.value = (await get<{ bindings: Binding[] }>(`/merchant/branches/${props.bid}/platform-bindings`)).bindings; loaded.value = true }
  catch (e) { error.value = errText(e) }
}
// a store with more than one brand names the brand with each shop
const several = computed(() => new Set(shops.value.map(b => b.brand_id)).size > 1)
const shopName = (b: { platform_name: string; brand_name: string }) => several.value ? `${b.brand_name} ${b.platform_name}` : b.platform_name

// ---- the orders pushed ----
const what = ref<'' | 'mismatch' | 'unmatched'>('')
// total: how many there are; the list is the latest of them (review 21f1e0c F13-12)
const pushes = reactive<{ items: Push[]; total: number; from: string; to: string; busy: boolean }>({ items: [], total: 0, from: '', to: '', busy: false })
// today's (the store's day), for the shops' list, whatever the filter;
// todaysCut: there are more today than the list holds, so a shop's count is "or more"
const todays = ref<Push[]>([]), todaysCut = ref(false)
// a quick change of filter can be answered out of order: only the last
// request's answer is shown (review a8647ba G-2)
let askedPushes = 0
async function loadPushes() {
  const n = ++askedPushes
  pushes.busy = true
  try {
    const r = await get<{ pushes: Push[]; total?: number; from: string; to: string }>(`/merchant/branches/${props.bid}/platform-pushes${what.value ? '?what=' + what.value : ''}`)
    if (n !== askedPushes) return
    Object.assign(pushes, { items: r.pushes, total: r.total ?? r.pushes.length, from: r.from, to: r.to })
    const t = await get<{ pushes: Push[]; total?: number }>(`/merchant/branches/${props.bid}/platform-pushes?from=${r.to}&to=${r.to}`)
    if (n === askedPushes) { todays.value = t.pushes; todaysCut.value = (t.total ?? 0) > t.pushes.length }
  } catch (e) { if (n === askedPushes) error.value = errText(e) } finally { if (n === askedPushes) pushes.busy = false }
}
watch(what, () => loadPushes())
function today(b: Binding) {
  const l = todays.value.filter(p => p.shop_ref === b.shop_ref && p.platform === b.platform_name && (!several.value || p.brand === b.brand_name))
  return { n: l.length, mis: l.filter(p => p.amount_check === 'mismatch').length, unm: l.filter(p => p.unmatched_lines > 0).length }
}

// ---- 未对应商品 and the numbers known ----
const unmatched = ref<Unmatched[]>([]), days = ref(30), maps = ref<ItemMap[]>([])
const goods = ref<Good[]>([])
const pick = reactive<Record<string, number>>({})
const ukey = (u: Unmatched) => `${u.brand_id}:${u.platform_id}:${u.ref || 'n:' + u.name}`
async function loadUnmatched() {
  try {
    const r = await get<{ unmatched: Unmatched[]; days: number }>(`/merchant/branches/${props.bid}/platform-unmatched`)
    unmatched.value = r.unmatched; days.value = r.days
    maps.value = (await get<{ maps: ItemMap[] }>(`/merchant/branches/${props.bid}/platform-item-maps`)).maps
  } catch (e) { error.value = errText(e) }
}
async function loadGoods() {
  try {
    const r = await get<{ categories: { items: (Good & { kind?: string; archived?: boolean })[] }[] }>(`/merchant/branches/${props.bid}/menu`)
    const seen = new Set<number>()
    goods.value = r.categories.flatMap(c => c.items).filter(i => (i.kind ?? 'goods') === 'goods' && !i.archived && !seen.has(i.id) && seen.add(i.id))
  } catch { /* the select stays empty */ }
}
const busy = ref('')
async function match(u: Unmatched) {
  const item = pick[ukey(u)]
  if (!item) return
  busy.value = ukey(u); error.value = ''; notice.value = ''
  try {
    const r = await post<{ lines: number; orders: number; skipped: number }>(`/merchant/branches/${props.bid}/platform-item-maps`,
      { brand_id: u.brand_id, platform_id: u.platform_id, ref: u.ref, name: u.ref ? '' : u.name, item_id: item })
    const name = goods.value.find(g => g.id === item)?.name ?? ''
    notice.value = t('oa.p.matched', { l: r.lines, o: r.orders, item: name }) + (r.skipped ? ' · ' + t('oa.p.skipped', { n: r.skipped }) : '')
    await Promise.all([loadUnmatched(), loadPushes()])
  } catch (e) { error.value = errText(e) } finally { busy.value = '' }
}
async function forget(x: ItemMap) {
  if (!confirm(t('oa.p.forget_q', { ref: x.ref, item: x.item }))) return
  error.value = ''
  try {
    await del(`/merchant/branches/${props.bid}/platform-item-maps?brand_id=${x.brand_id}&platform_id=${x.platform_id}&ref=${encodeURIComponent(x.ref)}`)
    await loadUnmatched()
  } catch (e) { error.value = errText(e) }
}

// ---- a binding code ----
const sheet = reactive<{ open: boolean; brand: number; platform: number; password: string; busy: boolean; error: string; code: string; until: string }>(
  { open: false, brand: 0, platform: 0, password: '', busy: false, error: '', code: '', until: '' })
const brands = computed(() => [...new Map(shops.value.map(b => [b.brand_id, b.brand_name])).entries()])
const platformsOf = computed(() => shops.value.filter(b => b.brand_id === sheet.brand && b.enabled))
const sheetName = computed(() => shops.value.find(b => b.brand_id === sheet.brand && b.platform_id === sheet.platform)?.platform_name ?? '')
function connect(b: Binding | null) {
  const first = b ?? shops.value.find(x => x.enabled && !x.partner_id) ?? shops.value.find(x => x.enabled)
  Object.assign(sheet, { open: true, brand: first?.brand_id ?? 0, platform: first?.platform_id ?? 0, password: '', busy: false, error: '', code: '', until: '' })
}
async function makeCode() {
  sheet.busy = true; sheet.error = ''
  try {
    const r = await post<{ code: string; expires_at: string }>(`/merchant/branches/${props.bid}/platform-bindings/code`,
      { brand_id: sheet.brand, platform_id: sheet.platform, password: sheet.password })
    sheet.code = r.code; sheet.until = r.expires_at
    void loadShops()
  } catch (e) { sheet.error = errText(e) } finally { sheet.busy = false; sheet.password = '' }
}
// the code's time left, by the second
const now = ref(Date.now())
const timer = setInterval(() => (now.value = Date.now()), 1000)
onUnmounted(() => clearInterval(timer))
const left = computed(() => {
  const s = Math.max(0, Math.floor((new Date(sheet.until).getTime() - now.value) / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
})
const gone = computed(() => !!sheet.until && new Date(sheet.until).getTime() <= now.value)

async function disconnect(b: Binding) {
  if (!confirm(t('oa.p.disconnect_q', { platform: shopName(b), shop: b.shop_ref }))) return
  error.value = ''
  try { await del(`/merchant/branches/${props.bid}/platform-bindings/${b.brand_id}/${b.platform_id}`); await loadShops() } catch (e) { error.value = errText(e) }
}

// orders the store delivers itself, taken from this platform or not: the owner's switch (mockup 04)
const shipBusy = ref('')
async function setShip(b: Binding, on: boolean) {
  error.value = ''; shipBusy.value = `${b.brand_id}:${b.platform_id}`
  try {
    shops.value = (await put<{ bindings: Binding[] }>(`/merchant/branches/${props.bid}/platform-bindings/${b.brand_id}/${b.platform_id}/store-delivery`, { on })).bindings
  } catch (e) { error.value = e instanceof ApiError && e.code === 'OWNER_ONLY' ? t('oa.p.ship_owner') : errText(e) } finally { shipBusy.value = '' }
}

onMounted(() => { void loadShops(); void loadPushes(); void loadUnmatched(); void loadGoods() })
</script>

<template>
  <div class="stack pp">
    <div v-if="error" class="banner bad" data-testid="pp-error">{{ error }}</div>
    <div v-if="!twoStep" class="banner warn" data-testid="pp-two-step">{{ t('oa.p.ts') }}</div>
    <div v-if="notice" class="banner ok" data-testid="pp-notice" @click="notice = ''">{{ notice }}</div>

    <section class="ox-panel">
      <div class="ox-panel-h row between wrap"><h2>{{ t('oa.p.shops') }}</h2>
        <button class="btn primary" data-testid="pp-connect" :disabled="!twoStep || !shops.some(b => b.enabled)" @click="connect(null)">＋ {{ t('oa.p.connect') }}</button></div>
      <p class="muted small">{{ t('oa.p.shops_hint') }}</p>
      <p v-if="shops.some(b => b.partner_id)" class="muted small" data-testid="pp-ship-hint">{{ t('oa.p.ship_hint') }}</p>
      <div class="ox-scroll">
        <table class="data" data-testid="pp-shops">
          <thead><tr><th>{{ t('oa.p.col.platform') }}</th><th v-if="several">{{ t('oa.p.col.brand') }}</th><th>{{ t('oa.p.col.shop') }}</th>
            <th>{{ t('oa.p.col.accept') }}</th><th>{{ t('oa.p.col.ship') }}</th><th>{{ t('oa.p.col.today') }}</th><th class="right"></th></tr></thead>
          <tbody>
            <tr v-for="b in shops" :key="b.brand_id + ':' + b.platform_id" :data-shop="b.shop_ref" :data-platform="b.platform_name">
              <td><b>{{ b.platform_name }}</b></td>
              <td v-if="several">{{ b.brand_name }}</td>
              <td><template v-if="b.partner_id"><code data-testid="pp-shop-ref">{{ b.shop_ref }}</code>
                <div class="muted small">{{ t('oa.p.by', { name: b.partner_name }) }}<template v-if="b.bound_at"> · {{ t('oa.p.since', { at: whenText(b.bound_at) }) }}</template></div></template>
                <template v-else><span class="muted" data-testid="pp-not-bound">{{ t('oa.p.not_bound') }}</span>
                  <div v-if="b.code_until" class="muted small">{{ t('oa.p.code_waiting', { at: whenText(b.code_until) }) }}</div></template></td>
              <td>{{ b.accept_mode ? t('oa.p.accept.' + b.accept_mode) : '—' }}</td>
              <td><label v-if="b.partner_id" class="pp-ship" :class="{ on: b.store_delivery }">
                <input type="checkbox" :checked="b.store_delivery" :disabled="shipBusy === b.brand_id + ':' + b.platform_id" data-testid="pp-ship"
                  @change="tick($event, on => setShip(b, on), () => !!shops.find(x => x.brand_id === b.brand_id && x.platform_id === b.platform_id)?.store_delivery)">
                <span data-testid="pp-ship-text">{{ t(b.store_delivery ? 'oa.p.ship.on' : 'oa.p.ship.off') }}</span></label>
                <span v-else class="muted">—</span></td>
              <td><template v-if="b.partner_id"><b data-testid="pp-today">{{ t('oa.p.today', { n: today(b).n + (todaysCut ? '+' : '') }) }}</b>
                <span v-if="today(b).mis || today(b).unm" class="muted small pp-bad">{{ t('oa.p.today_bad', { m: today(b).mis, u: today(b).unm }) }}</span></template>
                <span v-else class="muted">—</span></td>
              <td class="right"><span class="ox-ops">
                <button v-if="b.enabled" class="op" :disabled="!twoStep" data-testid="pp-code" @click="connect(b)">{{ b.partner_id ? t('oa.p.new_code') : t('oa.p.connect') }}</button>
                <button v-if="b.partner_id" class="op bad" data-testid="pp-disconnect" @click="disconnect(b)">{{ t('oa.p.disconnect') }}</button></span></td>
            </tr>
            <tr v-if="loaded && !shops.length"><td :colspan="several ? 7 : 6" class="ox-empty">{{ t('oa.p.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <div class="pp-two">
      <section class="ox-panel">
        <div class="ox-panel-h row between wrap"><h2>{{ t('oa.p.pushes') }}</h2>
          <span v-if="pushes.from" class="muted small" data-testid="pp-pushes-n">{{ t('oa.p.pushes_n', { from: pushes.from, to: pushes.to, n: pushes.total }) }}<template
            v-if="pushes.total > pushes.items.length"> · {{ t('oa.p.pushes_cut', { n: pushes.items.length }) }}</template></span></div>
        <div class="ox-chips" data-testid="pp-what">
          <button v-for="w in (['', 'mismatch', 'unmatched'] as const)" :key="w" type="button" :class="{ on: what === w }" :data-what="w || 'all'" @click="what = w">
            {{ t('oa.p.w.' + (w || 'all')) }}</button>
        </div>
        <div class="ox-scroll">
          <table class="data" data-testid="pp-pushes">
            <thead><tr><th>{{ t('oa.p.col.time') }}</th><th>{{ t('oa.p.col.no') }}</th><th v-if="several">{{ t('oa.p.col.brand') }}</th>
              <th class="num">{{ t('oa.p.col.ours') }}</th><th class="num">{{ t('oa.p.col.theirs') }}</th><th>{{ t('oa.p.col.check') }}</th></tr></thead>
            <tbody>
              <tr v-for="p in pushes.items" :key="p.order_id" :class="{ bad: p.amount_check === 'mismatch' }" :data-no="p.platform_order_no">
                <td class="small">{{ whenText(p.created_at) }}</td>
                <td><router-link :to="{ path: '/merchant/orders', query: { order: p.order_id } }">{{ p.platform_order_no }}</router-link>
                  <div class="muted small">{{ p.platform }} · {{ t('oa.p.st.' + p.status) }}</div></td>
                <td v-if="several">{{ p.brand }}</td>
                <td class="num">{{ m(p.our_total, p.currency) }}</td>
                <td class="num">{{ m(p.platform_paid, p.currency) }}</td>
                <td><span v-if="p.amount_check === 'mismatch'" class="tag bad" data-testid="pp-diff">{{ t('oa.p.diff', { d: m(Math.abs(p.difference), p.currency) }) }}</span>
                  <span v-else class="tag ok">{{ t('oa.p.ok') }}</span>
                  <span v-if="p.unmatched_lines" class="tag warn" data-testid="pp-unm">{{ t('oa.p.unm', { n: p.unmatched_lines }) }}</span>
                  <div v-if="p.deducted" class="muted small">{{ t('oa.p.deducted', { d: m(p.deducted, p.currency) }) }}</div>
                  <div v-if="p.credited" class="muted small" data-testid="pp-credited">{{ t('oa.p.credited', { d: m(p.credited, p.currency) }) }}</div></td>
              </tr>
              <tr v-if="!pushes.busy && !pushes.items.length"><td :colspan="several ? 6 : 5" class="ox-empty">{{ t('oa.p.pushes_none') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="ox-panel" data-testid="pp-unmatched-panel">
        <div class="ox-panel-h"><h2>{{ t('oa.p.unmatched') }} <span v-if="unmatched.length" class="tag bad">{{ unmatched.length }}</span></h2></div>
        <p class="muted small">{{ t('oa.p.unmatched_hint', { days }) }}</p>
        <div class="ox-scroll">
          <table class="data" data-testid="pp-unmatched">
            <thead><tr><th>{{ t('oa.p.col.name') }}</th><th class="num">{{ t('oa.p.col.price') }}</th><th>{{ t('oa.p.col.seen') }}</th><th>{{ t('oa.p.col.ours_item') }}</th></tr></thead>
            <tbody>
              <tr v-for="u in unmatched" :key="ukey(u)" :data-ref="u.ref || u.name">
                <td><b>{{ u.name }}</b><div class="muted small">{{ several ? u.brand + ' ' : '' }}{{ u.platform }} · <code v-if="u.ref">{{ u.ref }}</code><template v-else>{{ t('oa.p.no_ref') }}</template></div></td>
                <td class="num">{{ m(u.unit_price) }}</td>
                <td class="small">{{ t('oa.p.seen', { n: u.orders, q: u.qty }) }}<div class="muted">{{ whenText(u.last_at) }}</div></td>
                <td><div class="row">
                  <select v-model.number="pick[ukey(u)]" class="pp-pick" data-testid="pp-pick"><option :value="undefined" disabled>{{ t('oa.p.pick') }}</option>
                    <option v-for="g in goods" :key="g.id" :value="g.id">{{ g.code ? g.code + ' · ' : '' }}{{ g.name }}</option></select>
                  <button class="btn small primary" :disabled="!pick[ukey(u)] || busy === ukey(u)" data-testid="pp-match" @click="match(u)">{{ t('oa.p.match') }}</button></div></td>
              </tr>
              <tr v-if="!unmatched.length"><td colspan="4" class="ox-empty">{{ t('oa.p.unmatched_none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <template v-if="maps.length">
          <h3 class="pp-h3">{{ t('oa.p.maps') }}</h3>
          <table class="data small" data-testid="pp-maps">
            <tbody>
              <tr v-for="x in maps" :key="`${x.brand_id}:${x.platform_id}:${x.ref}`" :data-ref="x.ref">
                <td>{{ several ? x.brand + ' ' : '' }}{{ x.platform }} <code>{{ x.ref }}</code></td><td>→ {{ x.code ? x.code + ' · ' : '' }}{{ x.item }}</td>
                <td class="muted">{{ x.by }} · {{ whenText(x.created_at) }}</td>
                <td class="right"><button class="btn link small" data-testid="pp-forget" @click="forget(x)">{{ t('oa.p.forget') }}</button></td>
              </tr>
            </tbody>
          </table>
        </template>
      </section>
    </div>

    <div v-if="sheet.open" class="sheet-mask side" @click.self="sheet.open = false">
      <div class="sheet side pp-sheet" data-testid="pp-sheet">
        <div class="sheet-head row between"><h2>{{ t('oa.p.c.title') }}</h2>
          <button type="button" class="btn link" :aria-label="t('oa.close')" @click="sheet.open = false">✕</button></div>
        <div class="sheet-body stack">
          <div v-if="brands.length > 1" class="stack">{{ t('oa.p.col.brand') }}
            <div class="ox-chips"><button v-for="[id, name] in brands" :key="id" type="button" :class="{ on: sheet.brand === id }" :disabled="!!sheet.code"
              @click="sheet.brand = id; sheet.platform = platformsOf[0]?.platform_id ?? 0">{{ name }}</button></div></div>
          <div class="stack">{{ t('oa.p.col.platform') }}
            <div class="ox-chips" data-testid="pp-sheet-platforms"><button v-for="b in platformsOf" :key="b.platform_id" type="button" :class="{ on: sheet.platform === b.platform_id }"
              :disabled="!!sheet.code" :data-platform="b.platform_name" @click="sheet.platform = b.platform_id">{{ b.platform_name }}</button></div></div>
          <template v-if="!sheet.code">
            <form class="stack" @submit.prevent="makeCode">
              <label class="stack">{{ t('oa.f.password') }}<input v-model="sheet.password" type="password" autocomplete="current-password" required data-testid="pp-password" /></label>
              <div v-if="sheet.error" class="banner bad" data-testid="pp-sheet-error">{{ sheet.error }}</div>
              <button class="btn primary" :disabled="sheet.busy || !sheet.platform" data-testid="pp-make">{{ t('oa.p.c.make') }}</button>
            </form>
          </template>
          <template v-else>
            <b class="small">{{ t('oa.p.c.code') }}</b>
            <div class="pp-code" :class="{ gone }" data-testid="pp-code-shown">{{ sheet.code }}</div>
            <p class="muted small center">{{ gone ? t('oa.p.c.gone') : t('oa.p.c.left', { left }) }}</p>
            <ol class="pp-steps small">
              <li>{{ t('oa.p.c.s1', { platform: sheetName }) }}</li>
              <li>{{ t('oa.p.c.s2', { platform: sheetName }) }}</li>
              <li>{{ t('oa.p.c.s3', { platform: sheetName }) }}</li>
            </ol>
          </template>
          <div class="banner info small">ⓘ {{ t('oa.p.c.why') }}</div>
        </div>
        <div class="sheet-foot row"><button type="button" class="btn grow" data-testid="pp-sheet-done" @click="sheet.open = false">{{ t('oa.p.c.done') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pp-two { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 14px; align-items: start; }
@media (max-width: 1100px) { .pp-two { grid-template-columns: 1fr; } }
tr.bad td { background: #fdf0ee; }
.pp-pick { max-width: 180px; }
.pp-h3 { font-size: 14px; margin: 14px 0 6px; }
.pp-code { border: 2px dashed #e0b24c; background: #fdf5e4; border-radius: 12px; padding: 18px 10px; text-align: center; font: 700 34px/1.1 ui-monospace, Menlo, monospace; letter-spacing: 6px; }
.pp-code.gone { opacity: .4; text-decoration: line-through; }
.pp-steps { margin: 0; padding-inline-start: 20px; display: grid; gap: 6px; }
.center { text-align: center; }
.pp-bad { margin-inline-start: 8px; }
.pp-ship { display: inline-flex; align-items: center; gap: 6px; cursor: pointer; color: var(--muted); }
.pp-ship.on { color: var(--ok); font-weight: 600; }
</style>
