<script setup lang="ts">
// The card drawer (docs/CARD_MESSAGE_DESIGN.md §6.1). A customer picks
// products of the store they are talking to: what is in their cart, what
// they looked at lately, then the menu. The store's desk picks products
// (what the customer just named first, then what was sent lately), offers,
// the store itself and its customer groups; what cannot be sent is grey and says why. The
// platform's support first finds a store, then that store's products and
// offers, and gives a customer a platform coupon (§7.4).
// A store taking bookings also sends services (预约卡, docs/BOOKING_DESIGN.md
// §13), naming the person when it means them.
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '../../api'
import { locale, mn, money, t } from '../../i18n'
import { CARD_MAX, NOTE_MAX, adminCardPicks, cardKey, cardPicks, couponWords, giveSupportCoupon, payWords, type CardPick, type CardRef, type CardView } from '../../cards'
import { recentItems } from '../../cardRecent'
import { latest } from '../../retry'
import type { Storefront } from '../../types'
import { sellsServices } from '../../session'
import '../service/svcStrings'

type Tab = 'item' | 'offer' | 'store' | 'pcoupon' | 'group' | 'job' | 'svc'
const props = defineProps<{
  mode: 'customer' | 'desk' | 'platform'
  slug?: string // the customer's store
  bid?: number // the desk's store
  customer?: number // the desk's customer, for "just named"
  brand?: number
  tab?: Tab
  party?: string // the platform's conversation: c_<id> can be given a platform coupon
  // a store post (docs/FEED_PLAZA_DESIGN.md §5.2): products and offers only, no note, "add" rather than "send"
  post?: boolean
}>()
const emit = defineEmits<{ send: [refs: CardRef[], note: string, views: CardView[]]; close: [] }>()

// the platform chooses a store before its products and offers
const tab = ref<Tab>(props.mode === 'platform' && props.tab !== 'pcoupon' ? 'store' : props.tab ?? 'item')
const tabs = computed<Tab[]>(() => props.mode === 'desk' ? (props.post ? ['item', 'offer'] : ['item', ...(sellsServices() ? ['svc' as const] : []), 'offer', 'store', 'group', 'job'])
  : props.mode === 'platform' ? ['store', 'item', 'offer', ...(props.party?.startsWith('c_') ? ['pcoupon' as const] : [])] : [])
// the platform's chosen store (brand), whose products and offers it sends
const store = ref<{ brand: number; name: string } | null>(null)
const rows = ref<CardPick[] | null>(null), error = ref(''), q = ref('')
const chosen = ref<CardRef[]>([]), note = ref('')
// a booking card's person, by service (0: anyone)
const svcStaff = ref<Record<number, number>>({})
const cats = ref<string[]>([]), cat = ref('')

type Loaded = { rows: CardPick[]; cats: string[] }
const catsOf = (ps: CardPick[]) => [...new Set(ps.map(p => p.category ?? '').filter(Boolean))]
async function loadCustomer(): Promise<Loaded> {
  const s = await get<Storefront>(`/stores/${props.slug}?lang=${locale.value}`)
  const b = s.brand && !s.brand.is_main ? s.brand.id : 0
  const cur = s.branch.currency
  const inCart = new Set<number>()
  try { for (const l of JSON.parse(localStorage.getItem('cart:' + props.slug) || '{}').lines ?? []) inCart.add(Number(l.item_id)) } catch { /* none */ }
  const seen = recentItems(props.slug ?? '')
  const out: CardPick[] = [], names: string[] = []
  for (const c of s.categories) {
    const cn = mn(c)
    if (c.items.length) names.push(cn)
    for (const it of c.items) {
      if (out.some(p => p.card.id === it.id)) continue
      const view: CardView = { k: 'item', id: it.id, b: b || undefined, state: it.sold_out ? 'sold_out' : 'ok', name: mn(it), pic: it.image_url, price: it.price, currency: cur }
      const group = inCart.has(it.id) ? 'mentioned' : seen.includes(it.id) ? 'recent' : 'all'
      out.push({ card: { k: 'item', id: it.id, b: b || undefined }, view, group, category: cn, why: it.sold_out ? 'sold_out' : '' })
    }
  }
  return { rows: out, cats: names }
}
async function loadDesk(): Promise<Loaded> {
  const r = await cardPicks(props.bid!, tab.value as 'item' | 'offer' | 'store' | 'group' | 'job' | 'svc', props.customer ?? 0, props.brand)
  return { rows: r.picks, cats: catsOf(r.picks) }
}
async function loadPlatform(): Promise<Loaded> {
  if ((tab.value === 'item' || tab.value === 'offer') && !store.value) return { rows: [], cats: [] }
  const r = await adminCardPicks(tab.value as 'store' | 'item' | 'offer' | 'pcoupon', store.value?.brand ?? 0, tab.value === 'store' ? q.value.trim() : '')
  return { rows: r.picks, cats: catsOf(r.picks) }
}
// only the latest look-up is shown: a slow search never lands on another tab
const turn = latest()
async function load() {
  const mine = turn.next()
  rows.value = null; error.value = ''; cat.value = ''
  try {
    const r = await (props.mode === 'customer' ? loadCustomer() : props.mode === 'platform' ? loadPlatform() : loadDesk())
    if (mine()) { rows.value = r.rows; cats.value = r.cats }
  } catch (e) { if (mine()) { error.value = (e as Error).message; rows.value = [] } }
}
onMounted(load)
let typing = 0
watch(tab, () => { chosen.value = []; svcStaff.value = {}; clearTimeout(typing); if (props.mode === 'platform') q.value = ''; void load() })
// the platform searches stores on the server
watch(q, () => { if (props.mode === 'platform' && tab.value === 'store') { clearTimeout(typing); typing = window.setTimeout(() => void load(), 300) } })
function seeItems(p: CardPick) { store.value = { brand: p.card.id, name: p.view.name ?? '' }; tab.value = 'item' }

const shown = computed(() => {
  if (props.mode === 'platform' && tab.value === 'store') return rows.value ?? []
  const s = q.value.trim().toLowerCase()
  return (rows.value ?? []).filter(p => (!cat.value || p.category === cat.value) &&
    (!s || (p.view.name ?? '').toLowerCase().includes(s) || (p.code ?? '').toLowerCase() === s || (p.view.text ?? '').toLowerCase().includes(s)))
})
// the groups, in the order the drawer shows them
const groups = computed(() => {
  const named = props.mode === 'customer' ? 'cm.g_cart' : 'cm.g_named'
  const recent = props.mode === 'customer' ? 'cm.g_seen' : 'cm.g_sent'
  const out: { key: string; rows: CardPick[] }[] = []
  if (tab.value === 'item' && !q.value.trim() && !cat.value) {
    const a = shown.value.filter(p => p.group === 'mentioned'), b = shown.value.filter(p => p.group === 'recent')
    if (a.length) out.push({ key: named, rows: a })
    if (b.length) out.push({ key: recent, rows: b })
  }
  out.push({ key: tab.value === 'item' ? 'cm.g_all' : '', rows: shown.value })
  return out
})
const on = (p: CardPick) => chosen.value.some(c => cardKey(c) === cardKey(p.card))
function toggle(p: CardPick) {
  if (p.why) return
  if (on(p)) { chosen.value = chosen.value.filter(c => cardKey(c) !== cardKey(p.card)); return }
  // a platform coupon is given one at a time
  if (p.card.k === 'pcoupon') { chosen.value = [p.card]; return }
  // one kind to a message (§5.3): another kind starts again
  if (chosen.value.length && chosen.value[0].k !== p.card.k) chosen.value = []
  if (chosen.value.length >= CARD_MAX) return
  chosen.value = [...chosen.value, p.card]
}
const whyWord = (p: CardPick) => p.why ? t('cm.why_' + p.why) : ''
function line(v: CardView): string {
  switch (v.k) {
    case 'item': return money(v.price ?? 0, v.currency)
    case 'svc': return [money(v.price ?? 0, v.currency) + (v.from ? ' ' + t('bk.c.from') : ''), v.minutes ? t('bk.minutes', { n: v.minutes }) : ''].filter(Boolean).join(' · ')
    case 'coupon': return couponWords(v) + (v.left != null ? ' · ' + t('cm.left', { n: v.left }) : '')
    case 'tier': return t('cm.tier', { pay: money(v.pay ?? 0, v.currency), bonus: money(v.bonus ?? 0, v.currency) })
    case 'store': return v.open ? t('cm.open') : t('cm.closed')
    case 'group': return t('cm.group_members', { n: v.members ?? 0 })
    case 'pcoupon': return couponWords(v) + (v.where ? ' · ' + t('cm.pc_where', { where: v.where }) : '')
    case 'job': return [v.job_kind ? t('cm.job_' + v.job_kind) : '', payWords(v)].filter(Boolean).join(' · ')
    default: return v.text ?? ''
  }
}
const kindWord = (v: CardView) => v.k === 'item' || v.k === 'store' ? '' : t('cm.kind_' + v.k)
// the cards as sent: a booking card names its person
function withStaff(c: CardRef): CardRef {
  const b = c.k === 'svc' ? svcStaff.value[c.id] ?? 0 : 0
  return b ? { ...c, b } : c
}
const giving = ref(false)
const giveWhy: Record<string, string> = { COUPON_HAD: 'cm.pc_had', COUPON_BUDGET: 'cm.why_budget' }
async function send() {
  if (!chosen.value.length || giving.value) return
  const vs = chosen.value.map(c => {
    const p = (rows.value ?? []).find(x => cardKey(x.card) === cardKey(c))
    if (!p) return undefined
    const b = withStaff(c).b
    return b ? { ...p.view, b, staff: p.staff?.find(s => s.id === b)?.name } : p.view
  }).filter((v): v is CardView => !!v)
  // a platform coupon goes into the customer's account first, as "手工发" does; then the card says so
  if (chosen.value[0].k === 'pcoupon') {
    giving.value = true; error.value = ''
    try { await giveSupportCoupon(props.party ?? '', chosen.value[0].id) } catch (e) {
      const code = (e as { code?: string }).code ?? ''
      error.value = giveWhy[code] ? t(giveWhy[code]) : (e as Error).message
      giving.value = false
      return
    }
    giving.value = false
  }
  emit('send', chosen.value.map(withStaff), note.value.trim().slice(0, NOTE_MAX), vs)
}
</script>

<template>
  <div class="sheet-mask cpick-mask" @click.self="emit('close')">
    <div class="cpick" role="dialog" :aria-label="t('cm.pick_title')" data-testid="card-picker">
      <div class="cp-head">
        <b>{{ t('cm.pick_title') }}</b>
        <button type="button" class="btn link small" data-testid="card-picker-close" @click="emit('close')">{{ t('close') }}</button>
      </div>
      <div v-if="tabs.length" class="cp-tabs" role="tablist">
        <button v-for="x in tabs" :key="x" type="button" role="tab" :class="{ on: tab === x }" :data-testid="'card-tab-' + x" @click="tab = x">{{ t('cm.tab_' + x) }}</button>
      </div>
      <div v-if="mode === 'platform' && (tab === 'item' || tab === 'offer') && store" class="cp-store" data-testid="card-store-on">
        <b>{{ store.name }}</b><button type="button" class="btn link small" data-testid="card-store-change" @click="tab = 'store'">{{ t('cm.change_store') }}</button>
      </div>
      <input v-if="mode === 'platform' ? tab === 'store' || ((tab === 'item' || tab === 'offer') && store) : tab !== 'store'" v-model="q" class="cp-q" type="search"
        :placeholder="t(mode === 'platform' && tab === 'store' ? 'cm.search_store' : mode !== 'customer' && tab === 'item' ? 'cm.search_code' : 'cm.search')" data-testid="card-search" />
      <p v-if="tab === 'pcoupon'" class="muted small cp-pc-note" data-testid="card-pc-note">{{ t('cm.pc_note') }}</p>
      <div v-if="tab === 'item' && cats.length > 1" class="cp-cats">
        <button type="button" :class="{ on: !cat }" @click="cat = ''">{{ t('cm.all') }}</button>
        <button v-for="c in cats" :key="c" type="button" :class="{ on: cat === c }" @click="cat = c">{{ c }}</button>
      </div>
      <div class="cp-body">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div v-else-if="!rows" class="muted small cp-note">{{ t('loading') }}</div>
        <div v-else-if="mode === 'platform' && (tab === 'item' || tab === 'offer') && !store" class="muted small cp-note" data-testid="card-pick-store-first">{{ t('cm.pick_store_first') }}</div>
        <div v-else-if="!shown.length" class="muted small cp-note" data-testid="card-picker-empty">{{ t('cm.none') }}</div>
        <template v-for="g in groups" :key="g.key">
          <div v-if="g.key && g.rows.length" class="cp-group">{{ t(g.key) }}</div>
          <div v-for="p in g.rows" :key="g.key + cardKey(p.card)" class="cp-pickline">
          <button type="button" class="cp-row" :class="{ on: on(p), dis: !!p.why }" data-testid="card-pick" :data-kind="p.card.k" :data-id="p.card.id" @click="toggle(p)">
            <span v-if="p.card.k === 'item' || p.card.k === 'store' || p.card.k === 'group' || (p.card.k === 'svc' && p.view.pic)" class="pic"><img v-small="80" v-if="p.view.pic || p.view.logo" :src="p.view.pic || p.view.logo" alt="" loading="lazy" /><i v-else>{{ (p.view.name ?? '').slice(0, 1) }}</i></span>
            <span v-else class="pic kind">{{ kindWord(p.view).replace(/[[\]]/g, '') }}</span>
            <span class="txt">
              <b>{{ p.code ? p.code + ' · ' : '' }}{{ p.view.k === 'promo' ? p.view.text : p.view.name }}</b>
              <small>{{ p.view.k === 'promo' ? p.view.name : line(p.view) }}</small>
              <small v-if="p.why" class="why" data-testid="card-pick-why">{{ whyWord(p) }}</small>
            </span>
            <span class="tick" :aria-checked="on(p)" role="checkbox"></span>
          </button>
          <button v-if="mode === 'platform' && p.card.k === 'store'" type="button" class="btn small cp-see" data-testid="card-pick-items" @click="seeItems(p)">{{ t('cm.see_items') }} ›</button>
          <select v-if="p.card.k === 'svc' && on(p) && p.staff?.length" v-model.number="svcStaff[p.card.id]" class="cp-staff" :aria-label="t('cm.svc_who')" data-testid="card-svc-staff">
            <option :value="0">{{ t('cm.svc_anyone') }}</option>
            <option v-for="x in p.staff" :key="x.id" :value="x.id">{{ x.name }}</option>
          </select>
          </div>
        </template>
      </div>
      <div class="cp-foot">
        <span class="small">{{ t('cm.chosen', { n: chosen.length, max: CARD_MAX }) }}</span>
        <input v-if="!post" v-model="note" :maxlength="NOTE_MAX" :placeholder="t('cm.note')" data-testid="card-note" />
        <span v-else class="grow"></span>
        <button type="button" class="btn primary" :disabled="!chosen.length || giving" data-testid="card-send" @click="send">{{ t(chosen[0]?.k === 'pcoupon' ? 'cm.give' : post ? 'ps.add_cards' : 'ch.send') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cpick-mask { z-index: 70; }
.cpick { width: 100%; max-width: 560px; max-height: 86vh; display: flex; flex-direction: column; background: var(--paper, #fffaf2); border-radius: 18px 18px 0 0; overflow: hidden; }
@media (min-width: 768px) { .cpick { border-radius: 16px; margin: auto; } }
.cp-head { display: flex; align-items: center; justify-content: space-between; padding: 12px 16px 6px; }
.cp-head b { font-size: 16px; }
.cp-tabs { display: flex; gap: 6px; padding: 0 16px 6px; }
.cp-tabs button, .cp-cats button { border: 1px solid #ecdcc3; background: #fff; border-radius: 999px; padding: 4px 12px; font-size: 13px; color: #6f5a49; cursor: pointer; }
.cp-tabs button.on, .cp-cats button.on { background: #a02c20; border-color: #a02c20; color: #fff; }
.cp-q { display: block; box-sizing: border-box; width: auto; min-width: 0; margin: 0 16px 6px; padding: 8px 12px; border: 1px solid #ecdcc3; border-radius: 10px; background: #fff; font-size: 14px; }
.cp-cats { display: flex; gap: 6px; overflow-x: auto; padding: 0 16px 6px; flex: none; }
.cp-cats button { flex: none; }
.cp-body { flex: 1; min-height: 120px; overflow-y: auto; padding: 0 16px 8px; }
.cp-note { padding: 16px 0; text-align: center; }
.cp-group { margin: 10px 0 4px; font-size: 12px; font-weight: 600; color: #a02c20; }
.cp-pickline { display: flex; align-items: center; gap: 8px; border-bottom: 1px solid #f1e6d6; }
.cp-pickline .cp-row { border-bottom: 0; }
.cp-see { flex: none; }
.cp-staff { flex: none; max-width: 130px; padding: 4px 6px; border: 1px solid #ecdcc3; border-radius: 8px; background: #fff; font-size: 13px; }
.cp-store { display: flex; align-items: center; gap: 8px; padding: 0 16px 6px; font-size: 14px; }
.cp-pc-note { margin: 0 16px 6px; }
.cp-row { flex: 1; min-width: 0; width: 100%; display: flex; align-items: center; gap: 10px; padding: 8px 0; border: 0; border-bottom: 1px solid #f1e6d6; background: none; text-align: start; font: inherit; color: inherit; cursor: pointer; }
.cp-row.dis { opacity: .5; cursor: not-allowed; }
.cp-row .pic { flex: none; width: 46px; height: 46px; border-radius: 8px; overflow: hidden; background: #f3e6d2; display: grid; place-items: center; }
.cp-row .pic img { width: 100%; height: 100%; object-fit: cover; }
.cp-row .pic i { font-style: normal; font-weight: 700; color: #a02c20; }
.cp-row .pic.kind { font-size: 11px; color: #5b2b12; background: linear-gradient(135deg, #f1d79f, #e0b866); text-align: center; line-height: 1.2; padding: 2px; }
.cp-row .txt { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.cp-row .txt b { font-size: 14px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cp-row .txt small { font-size: 12px; color: #8a6f5c; overflow-wrap: anywhere; }
.cp-row .why { color: #b8322a; }
.cp-row .tick { flex: none; width: 20px; height: 20px; border-radius: 50%; border: 1.5px solid #cdb79b; }
.cp-row.on .tick { background: #a02c20; border-color: #a02c20; box-shadow: inset 0 0 0 3px #fff; }
.cp-foot { display: flex; gap: 8px; align-items: center; padding: 10px 16px calc(10px + env(safe-area-inset-bottom)); border-top: 1px solid #ecdcc3; background: #fff; }
.cp-foot .small { flex: none; color: #6f5a49; }
.cp-foot .grow { flex: 1; }
.cp-foot input { flex: 1; min-width: 0; padding: 8px 10px; border: 1px solid #ecdcc3; border-radius: 10px; font-size: 14px; }
</style>
