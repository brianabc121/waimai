<script setup lang="ts">
// One forwarder, as its customer sees it (docs/PARCEL_DESIGN.md §4.2–§4.6,
// §4.9, effect pictures 02–04): joining it for the warehouse address and the
// mark, forecasting parcels, the parcels by state (with the free days left),
// asking to pack those in stock (the lines that take them, each estimated by
// the server from the weights at intake; a pickup point or the door; the
// extras; what is declared; insurance), unclaimed parcels to claim, and the
// lines' prices.
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, del, get, newKey, post, put, upload } from '../../api'
import { loginRoute } from '../../customer'
import { money, t } from '../../i18n'
import { shrink } from '../../photo'
import type { Address } from '../../addresses'
import AddressSheet from '../AddressSheet.vue'
import PhoneInput from '../PhoneInput.vue'
import { isPhoneCheck } from '../../phoneMsg'
import ParcelHome from './ParcelHome.vue'
import MePage from '../me/MePage.vue'
import { describe, me } from '../me/me'
import { withTry } from '../../tryMode'
import { GOODS, days, departText, extraName, goodsText, kg, levelText, lineName, myPhoto, parcelStateText, perText, ruleName, sides,
  type ParcelEstimate, type ParcelMine, type ParcelStoreInfo, type ParcelView, type UnknownParcel } from '../../parcel'

const props = defineProps<{ slug: string }>()
const route = useRoute(), router = useRouter()
const base = computed(() => `/stores/${props.slug}/parcel`)
// a store getting ready answers only its owner's link to try it (tryMode.ts)
const at = (path = '') => withTry(props.slug, base.value + path)
const store = ref<ParcelStoreInfo | null>(null), parcels = ref<ParcelView[]>([]), error = ref(''), notice = ref(''), busy = ref(false)
const TABS = ['address', 'parcels', 'claim', 'lines'] as const
const tab = ref<string>(TABS.includes(route.query.tab as never) ? String(route.query.tab) : 'parcels')
watch(tab, v => { void router.replace({ query: { ...route.query, tab: v } }); if (v === 'claim') void loadUnknown() })
const cur = computed(() => store.value?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const joined = computed(() => !!store.value?.me)

async function load() {
  try {
    if (me.profile) {
      const r = await get<ParcelMine>(at(`/mine`)).catch(() => null)
      if (r) {
        store.value = r.store; parcels.value = r.parcels
        // only parcels still in stock stay chosen (review 5b80f72 F08-16)
        chosen.value = chosen.value.filter(id => r.parcels.some(p => p.id === id && p.status === 'stored'))
        return
      }
    }
    store.value = await get<ParcelStoreInfo>(at())
    if (!store.value.me && tab.value === 'parcels') tab.value = 'lines'
  } catch (e) { error.value = describe(e) }
}
watch(() => [me.profile?.id, props.slug], () => { void load() }, { immediate: true })
async function run(fn: () => Promise<unknown>, done = '') {
  busy.value = true; error.value = ''; notice.value = ''
  try { await fn(); notice.value = done; return true } catch (e) { error.value = describe(e); return false } finally { busy.value = false }
}

// ---- joining ----
const joinName = ref('')
watch(() => me.profile, p => { if (p && !joinName.value) joinName.value = (p as { nickname?: string }).nickname ?? '' }, { immediate: true })
async function join() {
  if (!me.profile) { void router.push(loginRoute(route.fullPath)); return }
  if (await run(() => post(at(`/join`), { name: joinName.value.trim() }))) { await load(); tab.value = 'address' }
}

// ---- the address, copied ----
async function copy(text: string) {
  try { await navigator.clipboard.writeText(text); notice.value = t('jy.c.copied') } catch { window.prompt(t('jy.c.copy'), text) }
}

// ---- forecasting ----
const fc = ref({ trackings: '', goods: '', qty: 1, goods_type: 'general', value: '', note: '', want_photo: false, ok: false })
const trackList = computed(() => fc.value.trackings.split(/[\s,，]+/).map(s => s.trim()).filter(Boolean))
async function forecast() {
  const list = trackList.value.map(tracking => ({ tracking, courier: '', goods: fc.value.goods.trim(), qty: Number(fc.value.qty) || 1, goods_type: fc.value.goods_type,
    value_cny: Math.round(Number(fc.value.value || 0) * 100), note: fc.value.note.trim(), want_photo: fc.value.want_photo }))
  if (await run(() => post(at(`/forecast`), { parcels: list }), t('jy.c.forecast_done', { n: list.length }))) {
    fc.value = { ...fc.value, trackings: '', goods: '', value: '', note: '', ok: false }
    await load(); tab.value = 'parcels'; ptab.value = 'forecast'
  }
}
const editing = ref<ParcelView | null>(null), ef = ref({ goods: '', qty: 1, goods_type: 'general', value: '', note: '', want_photo: false })
function edit(p: ParcelView) { editing.value = p; ef.value = { goods: p.goods, qty: p.qty || 1, goods_type: p.goods_type || 'general', value: p.value_cny ? String(p.value_cny / 100) : '', note: p.note, want_photo: p.want_photo } }
async function saveEdit() {
  const p = editing.value!
  if (await run(() => put(at(`/parcels/${p.id}`), { tracking: p.tracking, courier: p.courier, goods: ef.value.goods.trim(), qty: Number(ef.value.qty) || 1,
    goods_type: ef.value.goods_type, value_cny: Math.round(Number(ef.value.value || 0) * 100), note: ef.value.note.trim(), want_photo: ef.value.want_photo }))) { editing.value = null; await load() }
}
async function remove(p: ParcelView) { if (confirm(t('jy.c.delete_ask')) && await run(() => del(at(`/parcels/${p.id}`)))) await load() }

// ---- my parcels ----
const PTABS = ['forecast', 'stored', 'packing', 'shipped', 'problem'] as const
const ptab = ref<string>('stored')
const inTab = (p: ParcelView, k: string) => k === 'shipped' ? ['shipped', 'returned', 'disposed'].includes(p.status)
  : k === 'packing' ? ['packing', 'returning'].includes(p.status) : p.status === k
const shown = computed(() => parcels.value.filter(p => inTab(p, ptab.value)))
const count = (k: string) => parcels.value.filter(p => inTab(p, k)).length
const chosen = ref<number[]>([])
const toggle = (list: number[], id: number) => { const i = list.indexOf(id); i < 0 ? list.push(id) : list.splice(i, 1) }
const stored = computed(() => parcels.value.filter(p => p.status === 'stored'))
const allChosen = computed(() => stored.value.length > 0 && stored.value.every(p => chosen.value.includes(p.id)))
function chooseAll() { chosen.value = allChosen.value ? [] : stored.value.map(p => p.id) }

// ---- asking to pack ----
const packing = ref(false), estimates = ref<ParcelEstimate[]>([])
const pk = ref({ line_id: 0, how: 'pickup', point_id: 0, address: null as Address | null, extra_ids: [] as number[], insure: false, note: '', declared: {} as Record<number, { goods: string; value: string }>,
  receiver: { name: '', no: '' } })
const picking = ref(false)
async function startPack() {
  if (!chosen.value.length) return
  const ok = await run(async () => { estimates.value = (await post<{ lines: ParcelEstimate[] }>(at(`/estimate`), { parcel_ids: chosen.value })).lines })
  if (!ok) return
  const firstOk = estimates.value.find(e => e.takes && !e.problem)
  pk.value.line_id = firstOk?.line_id ?? 0
  pk.value.point_id = store.value?.points[0]?.id ?? 0
  pk.value.how = store.value?.points.length ? 'pickup' : 'delivery'
  pk.value.declared = Object.fromEntries(chosen.value.map(id => { const p = parcels.value.find(x => x.id === id); return [id, { goods: p?.goods ?? '', value: p?.value_cny ? String(p.value_cny / 100) : '' }] }))
  packing.value = true
}
const est = (id: number) => estimates.value.find(e => e.line_id === id)
const pline = computed(() => store.value?.lines.find(l => l.id === pk.value.line_id))
const lineExtras = computed(() => (store.value?.extras ?? []).filter(x => !x.line_ids.length || x.line_ids.includes(pk.value.line_id)))
const packReady = computed(() => !!pk.value.line_id && (pk.value.how === 'pickup' ? !!pk.value.point_id : !!pk.value.address)
  && (!pline.value?.needs_id || (!!pk.value.receiver.name.trim() && !!pk.value.receiver.no.trim())))
const chosenKg = computed(() => chosen.value.reduce((s, id) => s + (parcels.value.find(p => p.id === id)?.weight_g ?? 0), 0))
// the store's least, as the server holds it: so many parcels and so much
// weight, each when set (review 5b80f72 F08-3)
const fewParcels = computed(() => !!store.value && chosen.value.length < store.value.min_parcels)
const lightParcels = computed(() => !!store.value && chosenKg.value < store.value.min_weight_g)
const tooFew = computed(() => fewParcels.value || lightParcels.value)
let packKey = ''
async function submitPack() {
  if (!packReady.value) return
  packKey ||= newKey()
  const x = pk.value
  busy.value = true; error.value = ''
  try {
    const r = await post<{ access_token: string }>(at(`/request`), {
      parcel_ids: chosen.value, line_id: x.line_id, how: x.how, point_id: x.how === 'pickup' ? x.point_id : 0, address_id: x.how === 'delivery' ? x.address?.id ?? 0 : 0,
      extra_ids: x.extra_ids.filter(id => lineExtras.value.some(e => e.id === id)), insure: x.insure && !!pline.value?.insure_bp && !!store.value?.insurable,
      declared: chosen.value.map(id => ({ parcel_id: id, goods: x.declared[id]?.goods.trim() ?? '', value_cny: Math.round(Number(x.declared[id]?.value || 0) * 100) })),
      note: x.note.trim(), name: (me.profile as { nickname?: string } | null)?.nickname ?? '',
      receiver: pline.value?.needs_id ? { name: x.receiver.name.trim(), no: x.receiver.no.trim() } : null,
    }, { 'Idempotency-Key': packKey })
    packKey = ''
    void router.push(`/o/${r.access_token}`)
  } catch (e) {
    // the last ask may have gone through with what was chosen then: said so,
    // and the next try is a new one (review 5b80f72 F08-17)
    if (e instanceof ApiError && e.code === 'IDEMPOTENCY_CONFLICT') { packKey = ''; error.value = t('jy.c.maybe_sent'); void load() }
    else error.value = describe(e)
  }
  busy.value = false
}

// ---- claiming ----
const unknown = ref<UnknownParcel[]>([]), claiming = ref<UnknownParcel | null>(null), claimNo = ref(''), claimShot = ref<File | null>(null)
async function loadUnknown() { unknown.value = (await get<{ parcels: UnknownParcel[] }>(at(`/unknown`)).catch(() => ({ parcels: [] }))).parcels }
// opened on the claim tab (a reload, the way back): its list too (review 5b80f72 F08-2)
if (tab.value === 'claim') void loadUnknown()
async function claim() {
  const u = claiming.value
  if (!u || claimNo.value.trim().length < 6) return
  const q = at(`/unknown/${u.id}/claim?tracking=${encodeURIComponent(claimNo.value.trim())}`)
  if (await run(async () => { if (claimShot.value) await upload(q, await shrink(claimShot.value)); else await post(q) }, t('jy.c.claim_sent'))) {
    claiming.value = null; claimNo.value = ''; claimShot.value = null; void loadUnknown()
  }
}
// ---- a problem parcel: ship, send back, let go (§4.9) ----
async function decide(p: ParcelView, decision: 'ship' | 'dispose') {
  if (decision === 'dispose' && !confirm(t('jy.as.dispose_ask'))) return
  if (await run(() => post(at(`/parcels/${p.id}/decide`), { decision }), t(decision === 'ship' ? 'jy.as.ship_done' : 'jy.as.dispose_done'))) await load()
}
const returning = ref<ParcelView | null>(null), rt = ref({ name: '', phone: '', address: '', note: '' })
let returnKey = ''
function startReturn(p: ParcelView) { returning.value = p; rt.value = { name: '', phone: '', address: '', note: '' }; returnKey = ''; error.value = '' }
const returnReady = computed(() => !!rt.value.name.trim() && !!rt.value.phone && !!rt.value.address.trim())
// the seller's number, checked as the server does (PhoneInput); the seller is in China
const rtPhone = ref<InstanceType<typeof PhoneInput> | null>(null)
async function submitReturn() {
  const p = returning.value
  if (!p || !returnReady.value) return
  if (rtPhone.value && !rtPhone.value.check()) return
  returnKey ||= newKey()
  busy.value = true; error.value = ''
  try {
    const r = await post<{ access_token: string }>(at(`/return`), {
      parcel_id: p.id, to: { name: rt.value.name.trim(), phone: rt.value.phone, address: rt.value.address.trim() }, note: rt.value.note.trim(),
    }, { 'Idempotency-Key': returnKey })
    returnKey = ''
    void router.push(`/o/${r.access_token}`)
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && rtPhone.value) rtPhone.value.showError(e.code, e.details)
    else error.value = describe(e)
  }
  busy.value = false
}
const decideBy = (p: ParcelView) => p.decide_by ? t('jy.as.decide_by', { date: day(p.decide_by), what: t('jy.as.def.' + (store.value?.problem_default ?? 'dispose')) }) : ''

const day = (iso: string | null) => iso ? iso.slice(0, 10) : ''
const insurePct = (bp: number) => `${bp / 100}%`
</script>

<template>
  <MePage :title="store?.name ?? t('jy.c.mine')" back="/me/parcels" open>
    <div v-if="error" class="banner bad" data-testid="ps-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="ps-notice">{{ notice }}</div>
    <template v-if="store">
      <!-- joining -->
      <div v-if="!joined" class="card stack" data-testid="ps-join">
        <b>{{ store.name }}</b>
        <p class="small muted">{{ t('jy.c.storage', { free: store.free_days, fee: m(store.per_day), max: store.max_days }) }}</p>
        <template v-if="me.profile">
          <label class="field"><span>{{ t('jy.c.join_name') }}</span><input v-model="joinName" maxlength="30" data-testid="ps-join-name" /></label>
          <button class="btn primary block" :disabled="busy" data-testid="ps-join-go" @click="join">{{ t('jy.c.join') }}</button>
        </template>
        <button v-else class="btn primary block" @click="join">{{ t('jy.c.login') }}</button>
      </div>
      <div v-else class="card markcard"><span class="small muted">{{ t('jy.mark') }}</span><b class="mark" data-testid="ps-mark">{{ store.me!.mark }}</b>
        <span v-if="store.me!.level" class="lvtag" data-testid="ps-level">{{ levelText(store.me!.level) }}</span></div>

      <nav class="ps-tabs" role="tablist">
        <button v-for="k in TABS" v-show="joined || k === 'lines'" :key="k" role="tab" :class="{ on: tab === k }" :data-tab="k" @click="tab = k">{{ t('jy.c.t.' + k) }}</button>
      </nav>

      <!-- the warehouse address, and forecasting -->
      <template v-if="tab === 'address' && store.me">
        <div v-for="a in store.me.addresses" :key="a.warehouse_id" class="card stack addr" data-testid="ps-address">
          <b>{{ t('jy.c.addr_title') }} · {{ a.name }}</b>
          <p class="banner warn small">{{ t('jy.c.addr_tip') }}</p>
          <div v-for="[k, v] in [['jy.c.receiver', a.contact], ['jy.c.phone', a.phone], ['jy.c.region', a.region], ['jy.c.address', a.address], ['jy.c.postcode', a.postcode]].filter(x => x[1])" :key="k" class="arow">
            <span class="muted small">{{ t(k) }}</span><span class="grow">{{ v }}</span><button class="btn small" @click="copy(v)">{{ t('jy.c.copy') }}</button></div>
          <button class="btn primary block" data-testid="ps-copy-all" @click="copy(a.full)">{{ t('jy.c.copy_all') }}</button>
        </div>
        <div class="card stack" data-testid="ps-forecast">
          <b>{{ t('jy.c.forecast') }}</b><p class="small muted">{{ t('jy.c.forecast_sub') }}</p>
          <label class="field"><span>{{ t('jy.c.trackings') }}</span><textarea v-model="fc.trackings" rows="3" maxlength="2000" data-testid="fc-trackings"></textarea></label>
          <label class="field"><span>{{ t('jy.goods') }}</span><input v-model="fc.goods" maxlength="60" :placeholder="t('jy.c.goods_ph')" data-testid="fc-goods" /></label>
          <div class="g2">
            <label class="field"><span>{{ t('jy.goods_type') }}</span><select v-model="fc.goods_type"><option v-for="g in GOODS" :key="g" :value="g">{{ goodsText(g) }}</option></select></label>
            <label class="field"><span>{{ t('jy.qty') }}</span><input v-model.number="fc.qty" type="number" min="1" max="999" /></label>
            <label class="field"><span>{{ t('jy.value') }}</span><input v-model="fc.value" type="number" min="0" step="0.01" data-testid="fc-value" /></label>
          </div>
          <label class="field"><span>{{ t('jy.c.p.note') }}</span><input v-model="fc.note" maxlength="200" /></label>
          <label class="check"><input v-model="fc.want_photo" type="checkbox" />{{ t('jy.c.want_photo') }}</label>
          <details v-if="store.rules" class="rules" data-testid="fc-rules"><summary class="small">{{ t('jy.r.see') }}</summary>
            <p class="small"><b>{{ t('jy.r.ban') }}</b>：{{ store.rules.ban.map(ruleName).join('、') }}</p>
            <p v-if="store.rules.limit.length" class="small"><b>{{ t('jy.r.limit') }}</b>：{{ store.rules.limit.map(ruleName).join('、') }}</p>
            <p v-if="store.rules.store.length" class="small"><b>{{ t('jy.r.store') }}</b>：{{ store.rules.store.map(r => r.name).join('、') }}</p>
          </details>
          <label class="check"><input v-model="fc.ok" type="checkbox" data-testid="fc-ok" />{{ t('jy.c.not_banned') }}</label>
          <button class="btn primary block" :disabled="busy || !trackList.length || !fc.ok" data-testid="fc-go" @click="forecast">{{ t('jy.c.forecast_go') }}</button>
        </div>
      </template>

      <!-- my parcels -->
      <template v-else-if="tab === 'parcels' && store.me">
        <div class="chips">
          <button v-for="k in PTABS" :key="k" :class="{ on: ptab === k }" :data-ptab="k" @click="ptab = k">{{ t('jy.c.t_' + k) }} <i>{{ count(k) }}</i></button>
        </div>
        <div v-if="ptab === 'stored' && stored.length" class="row between">
          <label class="check"><input type="checkbox" :checked="allChosen" @change="chooseAll" />{{ t('jy.c.select_all') }}</label>
          <span class="small muted">{{ t('jy.c.storage', { free: store.free_days, fee: m(store.per_day), max: store.max_days }) }}</span>
        </div>
        <div v-if="!shown.length" class="card empty">{{ t('jy.c.none') }}</div>
        <div v-for="p in shown" :key="p.id" class="card parcel" data-testid="ps-parcel" :data-tracking="p.tracking" :data-status="p.status">
          <label v-if="p.status === 'stored'" class="pick"><input type="checkbox" :checked="chosen.includes(p.id)" :data-id="p.id" @change="toggle(chosen, p.id)" /></label>
          <img v-if="p.photos.length" :src="myPhoto(p.photos[0].id)" alt="" class="ph" loading="lazy" />
          <div class="grow">
            <div class="row between"><b class="mono">{{ p.tracking }}</b><span class="tag" :class="p.status === 'problem' ? 'bad' : p.status === 'stored' ? 'ok' : ''">{{ parcelStateText(p) }}</span></div>
            <div class="small">{{ p.goods || '—' }}<template v-if="p.qty > 1"> ×{{ p.qty }}</template><template v-if="p.goods_type"> · {{ goodsText(p.goods_type) }}</template>
              <template v-if="p.value_cny"> · {{ t('jy.yuan', { n: p.value_cny / 100 }) }}</template></div>
            <div class="small muted"><template v-if="p.weight_g">{{ kg(p.weight_g) }}</template><template v-if="p.l"> · {{ sides(p) }}</template>
              <template v-if="p.stored_at"> · {{ t('jy.stored_on') }} {{ day(p.stored_at) }}</template>
              <template v-if="p.free_left != null"> · <b :class="{ red: p.free_left < 5 }">{{ p.free_left >= 0 ? t('jy.free_left', { n: p.free_left }) : t('jy.over_days', { n: -p.free_left }) }}</b></template></div>
            <a v-if="p.photo_link" class="small" :href="p.photo_link" target="_blank" rel="noopener noreferrer">{{ t('jy.photo_link') }} ›</a>
            <div v-if="p.problem_note" class="small red">{{ p.problem_note }}</div>
            <template v-if="p.status === 'problem'">
              <div v-if="p.decide_by" class="small muted" data-testid="ps-decide-by">{{ decideBy(p) }}</div>
              <div v-if="p.problem === 'banned'" class="small red">{{ t('jy.as.banned_no_ship') }}</div>
              <div class="row acts">
                <button v-if="p.problem !== 'banned'" class="btn small" data-testid="ps-ship" @click="decide(p, 'ship')">{{ t('jy.as.ship') }}</button>
                <button class="btn small" data-testid="ps-return" @click="startReturn(p)">{{ t('jy.as.return') }}</button>
                <button class="btn small" data-testid="ps-dispose" @click="decide(p, 'dispose')">{{ t('jy.as.dispose') }}</button>
              </div>
            </template>
            <div v-else-if="p.status === 'stored'" class="row acts"><button class="btn small link" data-testid="ps-return" @click="startReturn(p)">{{ t('jy.as.return') }}</button></div>
            <router-link v-if="p.shipment_no" class="small" :to="'/orders?no=' + p.shipment_no">{{ t('jy.c.shipment', { no: p.shipment_no }) }} ›</router-link>
            <div v-if="p.status === 'forecast'" class="row acts"><button class="btn small" @click="edit(p)">{{ t('jy.c.edit') }}</button>
              <button class="btn small" @click="remove(p)">{{ t('jy.c.delete') }}</button></div>
          </div>
        </div>
        <div v-if="ptab === 'stored' && stored.length" class="packbar">
          <span v-if="fewParcels" class="small muted" data-testid="ps-min-n">{{ t('jy.c.p.min', { n: store.min_parcels }) }}</span>
          <span v-if="lightParcels" class="small muted" data-testid="ps-min-kg">{{ t('jy.c.p.min_kg', { kg: kg(store.min_weight_g) }) }}</span>
          <button class="btn primary block" :disabled="!chosen.length || busy || tooFew" data-testid="ps-pack" @click="startPack">{{ t('jy.c.pack_n', { n: chosen.length }) }}</button>
        </div>
      </template>

      <!-- claiming -->
      <template v-else-if="tab === 'claim' && store.me">
        <p class="small muted">{{ t('jy.c.claim_sub') }}</p>
        <div v-if="!unknown.length" class="card empty">{{ t('jy.c.none') }}</div>
        <div v-for="u in unknown" :key="u.id" class="card parcel" data-testid="ps-unknown">
          <div class="grow"><b class="mono">…{{ u.last4 }}</b> <span class="small muted">{{ u.courier }} · {{ day(u.stored_at) }} · {{ kg(u.weight_g) }}</span>
            <div v-if="u.claimed" class="small muted">{{ t('jy.c.claimed') }}</div>
            <button v-else class="btn small" data-testid="ps-claim" @click="claiming = u">{{ t('jy.c.claim_go') }}</button></div>
        </div>
      </template>

      <!-- the lines and prices, the rules, real times (§4.2) -->
      <template v-else>
        <ParcelHome :slug="slug" :info="store" />
      </template>
    </template>

    <!-- asking to pack -->
    <div v-if="packing && store" class="sheet-mask" @click.self="packing = false">
      <div class="sheet" data-testid="ps-pack-sheet">
        <div class="sheet-head row between"><b>{{ t('jy.c.pack') }} · {{ t('jy.parcels_n', { n: chosen.length }) }}</b><button class="btn link" :aria-label="t('close')" @click="packing = false">×</button></div>
        <div class="sheet-body">
          <b>{{ t('jy.c.p.lines') }}</b>
          <p class="small muted">{{ t('jy.c.p.est_note') }}</p>
          <label v-for="l in store.lines" :key="l.id" class="lineopt" :class="{ off: !est(l.id)?.takes || !!est(l.id)?.problem }" :data-line="l.name">
            <input v-model.number="pk.line_id" type="radio" :value="l.id" :disabled="!est(l.id)?.takes || !!est(l.id)?.problem" />
            <span class="grow"><b>{{ lineName(l) }}</b><span class="small muted"> · {{ days(l) }} · {{ departText(l.depart_days) }}</span>
              <span v-if="!est(l.id)?.takes" class="small red"><br />{{ t('jy.c.p.not_take') }}</span>
              <span v-else-if="est(l.id)?.problem" class="small red"><br />{{ t('jy.c.p.problem.' + est(l.id)?.problem) }}</span></span>
            <b v-if="est(l.id)?.takes && !est(l.id)?.problem" class="est">{{ t('jy.c.p.est', { amount: m(est(l.id)!.total) }) }}</b>
          </label>
          <b class="sec">{{ t('jy.c.p.how') }}</b>
          <div class="row wrap">
            <label class="check"><input v-model="pk.how" type="radio" value="pickup" :disabled="!store.points.length" />{{ t('jy.how.pickup') }}</label>
            <label class="check"><input v-model="pk.how" type="radio" value="delivery" data-testid="pk-delivery" />{{ t('jy.how.delivery') }}</label>
          </div>
          <select v-if="pk.how === 'pickup'" v-model.number="pk.point_id" data-testid="pk-point"><option v-for="p in store.points" :key="p.id" :value="p.id">{{ p.name }} · {{ p.address }}</option></select>
          <div v-else class="row"><span class="grow small">{{ pk.address ? (pk.address.place_name || pk.address.place_address) + (pk.address.unit ? ' · ' + pk.address.unit : '') : '' }}</span>
            <button class="btn small" data-testid="pk-address" @click="picking = true">{{ t(pk.address ? 'hv.change' : 'jy.c.p.pick_address') }}</button></div>
          <template v-if="lineExtras.length">
            <b class="sec">{{ t('jy.c.p.extras') }}</b>
            <label v-for="x in lineExtras" :key="x.id" class="check"><input type="checkbox" :checked="pk.extra_ids.includes(x.id)" @change="toggle(pk.extra_ids, x.id)" />{{ extraName(x) }} · {{ m(x.price) }} {{ perText(x.per) }}</label>
          </template>
          <b class="sec">{{ t('jy.c.p.declare') }}</b>
          <div v-for="id in chosen" :key="id" class="decl">
            <span class="mono small">…{{ parcels.find(p => p.id === id)?.tracking.slice(-6) }}</span>
            <input v-model="pk.declared[id].goods" maxlength="60" :placeholder="t('jy.goods')" />
            <input v-model="pk.declared[id].value" type="number" min="0" step="0.01" :placeholder="t('jy.value')" />
          </div>
          <template v-if="pline?.needs_id">
            <b class="sec">{{ t('jy.as.id.title') }}</b>
            <p class="small muted">{{ t('jy.as.id.sub') }}</p>
            <div class="g2">
              <label class="field"><span>{{ t('jy.as.id.name') }}</span><input v-model="pk.receiver.name" maxlength="80" autocomplete="off" data-testid="pk-id-name" /></label>
              <label class="field"><span>{{ t('jy.as.id.no') }}</span><input v-model="pk.receiver.no" maxlength="40" autocomplete="off" data-testid="pk-id-no" /></label>
            </div>
          </template>
          <label v-if="pline?.insure_bp && store.insurable" class="check"><input v-model="pk.insure" type="checkbox" />{{ t('jy.c.p.insure') }} · {{ t('jy.insure_rate', { pct: insurePct(pline.insure_bp), min: m(pline.insure_min) }) }}</label>
          <label class="field"><span>{{ t('jy.c.p.note') }}</span><input v-model="pk.note" maxlength="200" /></label>
          <p class="small muted">{{ t('jy.c.p.storage_note') }}</p>
          <div v-if="error" class="banner bad">{{ error }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!packReady || busy" data-testid="pk-submit" @click="submitPack">{{ t('jy.c.p.submit') }}</button></div>
      </div>
    </div>
    <div v-if="picking && store" class="sheet-mask" @click.self="picking = false">
      <AddressSheet :slug="slug" :currency="cur" :selected="pk.address?.id ?? null" @select="a => { pk.address = a; picking = false }" @close="picking = false" />
    </div>

    <!-- editing a forecast -->
    <div v-if="editing" class="sheet-mask" @click.self="editing = null">
      <div class="sheet">
        <div class="sheet-head"><b class="mono">{{ editing.tracking }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.goods') }}</span><input v-model="ef.goods" maxlength="60" /></label>
          <div class="g2">
            <label class="field"><span>{{ t('jy.goods_type') }}</span><select v-model="ef.goods_type" :disabled="editing.status !== 'forecast'"><option v-for="g in GOODS" :key="g" :value="g">{{ goodsText(g) }}</option></select></label>
            <label class="field"><span>{{ t('jy.qty') }}</span><input v-model.number="ef.qty" type="number" min="1" max="999" /></label>
            <label class="field"><span>{{ t('jy.value') }}</span><input v-model="ef.value" type="number" min="0" step="0.01" /></label>
          </div>
          <label class="field"><span>{{ t('jy.c.p.note') }}</span><input v-model="ef.note" maxlength="200" /></label>
          <label class="check"><input v-model="ef.want_photo" type="checkbox" />{{ t('jy.c.want_photo') }}</label>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy" @click="saveEdit">{{ t('jy.s.save') }}</button></div>
      </div>
    </div>

    <!-- sending one back to its seller -->
    <div v-if="returning && store" class="sheet-mask" @click.self="returning = null">
      <div class="sheet" data-testid="return-sheet">
        <div class="sheet-head row between"><b>{{ t('jy.as.r.title') }} · <span class="mono">{{ returning.tracking }}</span></b><button class="btn link" :aria-label="t('close')" @click="returning = null">×</button></div>
        <div class="sheet-body">
          <p class="small muted">{{ t('jy.as.r.sub', { fee: m(store.return_fee ?? 0) }) }}</p>
          <label class="field"><span>{{ t('jy.as.r.name') }}</span><input v-model="rt.name" maxlength="80" data-testid="rt-name" /></label>
          <div class="pfield"><span>{{ t('jy.as.r.phone') }}</span><PhoneInput ref="rtPhone" v-model="rt.phone" required country="CN" :label="t('jy.as.r.phone')" testid="rt-phone" /></div>
          <label class="field"><span>{{ t('jy.as.r.address') }}</span><textarea v-model="rt.address" maxlength="300" rows="3" data-testid="rt-address"></textarea></label>
          <label class="field"><span>{{ t('jy.as.r.note') }}</span><input v-model="rt.note" maxlength="200" /></label>
          <div v-if="error" class="banner bad">{{ error }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!returnReady || busy" data-testid="rt-submit" @click="submitReturn">{{ t('jy.as.r.submit') }}</button></div>
      </div>
    </div>

    <!-- claiming one -->
    <div v-if="claiming" class="sheet-mask" @click.self="claiming = null">
      <div class="sheet" data-testid="claim-sheet">
        <div class="sheet-head"><b>{{ t('jy.c.claim_go') }} · …{{ claiming.last4 }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.c.claim_full') }}</span><input v-model="claimNo" maxlength="40" data-testid="claim-no" /></label>
          <label class="field"><span>{{ t('jy.c.claim_shot') }}</span><input type="file" accept="image/*" @change="claimShot = ($event.target as HTMLInputElement).files?.[0] ?? null" /></label>
          <div v-if="error" class="banner bad">{{ error }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy || claimNo.trim().length < 6" data-testid="claim-go" @click="claim">{{ t('jy.c.claim_go') }}</button></div>
      </div>
    </div>
  </MePage>
</template>

<style scoped>
.markcard { display: flex; align-items: baseline; gap: 10px; flex-wrap: wrap; }
.lvtag { font-size: 12px; color: #8a6a1f; background: #fbf3df; border: 1px solid #ead9ad; border-radius: 999px; padding: 1px 8px; }
.mark { font-family: ui-monospace, Menlo, monospace; font-size: 22px; color: var(--red); letter-spacing: 1px; }
.ps-tabs { display: flex; gap: 6px; overflow-x: auto; margin: 4px 0; }
.ps-tabs button, .chips button { flex: none; border: 0; background: none; padding: 6px 12px; border-radius: 999px; font: inherit; font-size: 14px; color: var(--muted); cursor: pointer; }
.ps-tabs button.on, .chips button.on { background: var(--gold); color: var(--ink); font-weight: 600; }
.chips { display: flex; gap: 4px; overflow-x: auto; }
.chips i { font-style: normal; font-variant-numeric: tabular-nums; opacity: .8; }
.arow { display: flex; align-items: center; gap: 8px; border-bottom: 1px dashed var(--line); padding: 4px 0; }
.arow > .muted { flex: none; width: 72px; }
.g2 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 0 8px; }
.parcel { display: flex; gap: 10px; align-items: flex-start; }
.parcel .ph { width: 56px; height: 56px; object-fit: cover; border-radius: 8px; flex: none; }
.pick { padding-top: 2px; }
.mono { font-family: ui-monospace, Menlo, monospace; }
.red { color: var(--red); }
.acts { gap: 6px; margin-top: 6px; }
.packbar { position: sticky; bottom: calc(var(--tabbar-h, 0px) + 8px); display: grid; gap: 4px; }
.lineopt { display: flex; gap: 8px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; margin-bottom: 6px; }
.lineopt.off { opacity: .55; }
.est { white-space: nowrap; color: var(--red); }
.sec { display: block; margin: 12px 0 6px; }
.rules summary { cursor: pointer; color: var(--red); }
.rules p { margin: 4px 0; }
.decl { display: grid; grid-template-columns: 70px minmax(0, 1fr) 100px; gap: 6px; align-items: center; margin-bottom: 6px; }
</style>
