<script setup lang="ts">
// The store's "rider chats" page (docs/RIDER_CHAT_DESIGN.md §7): what
// customers and riders wrote about the store's orders, read only. It rings
// no bell and counts nothing unread; the page asks again every few seconds
// while it is open.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { day } from '../chat'
import { t } from '../i18n'
import { can, session } from '../session'
import type { RiderChat, RiderMsg } from '../riderChat'
import { deskLastLine, deskStats, storeRiderChat, storeRiderChats, type RiderChatList, type RiderChatRow } from '../riderChatDesk'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import { latest } from '../retry'
import BrandSeg from './brands/BrandSeg.vue'
import OxPager from './OxPager.vue'
import RiderChatLog from './chat/RiderChatLog.vue'
import '../officeStrings'
import './chat/deskpage.css'
import './chat/deskStrings'
import DeskIcon from './chat/DeskIcon.vue'
import { avaColour } from './chat/deskAva'
import CustomerCard from './chat/CustomerCard.vue'
import CustomerMoments from './chat/CustomerMoments.vue'
import './chat/customercard.css'
import type { CustomerCardData } from '../customerCard'

const bid = session.branchId!
const stickerSide = { kind: 'store', bid } as const // the stickers in the conversations, as the store sees them
const route = useRoute(), router = useRouter()
const filter = reactive({ q: '', state: '' as '' | 'active' | 'closed', missed: false, rider: 0, page: 1 })
const { pick: brandPick } = useBrandPick('rider-chats', brandsHere, true)
const data = ref<RiderChatList | null>(null)
const error = ref('')
const selectedId = computed(() => Number(route.query.order) || 0)
const current = ref<RiderChat | null>(null)
const msgs = ref<RiderMsg[]>([])
const stats = computed(() => deskStats(msgs.value))
const pages = computed(() => Math.max(1, Math.ceil((data.value?.total ?? 0) / 20)))
const infoOpen = ref(false)
// the tabs: all, going on, closed, with a missed call (one at a time, like the customer messages)
const tab = computed(() => filter.missed ? 'missed' : filter.state || 'all')
function setTab(v: 'all' | 'active' | 'closed' | 'missed') { filter.state = v === 'active' || v === 'closed' ? v : ''; filter.missed = v === 'missed' }

// the numbers: how many conversations are going on, had a call nobody
// answered, are closed. On the empty side (nothing picked) each a tap to
// list them; the missed ones also on the red pill in the title and on the
// tab, which stay with a conversation open. So they are read again with the
// list, every few seconds and whatever is open, and only the latest reading
// lands: with a conversation open they stayed as they were at its opening,
// and a slow answer for the brand picked before replaced the next brand's
// (review 21f1e0c F10a-11). One row each: the number is its total
const counts = ref<{ active: number; missed: number; closed: number } | null>(null)
const countsRead = latest()
async function loadCounts() {
  const brand = brandPick.value, mine = countsRead.next()
  try {
    const [a, m, c] = await Promise.all([storeRiderChats(bid, { state: 'active', brand, page_size: 1 }), storeRiderChats(bid, { missed: true, brand, page_size: 1 }), storeRiderChats(bid, { state: 'closed', brand, page_size: 1 })])
    if (mine()) counts.value = { active: a.total, missed: m.total, closed: c.total }
  } catch { if (mine()) counts.value = null }
}

// only the latest reading lands: a slow one for words since changed is
// dropped (review 5b80f72 F10a-19)
const listRead = latest()
async function loadList() {
  const mine = listRead.next()
  try {
    const got = await storeRiderChats(bid, { ...filter, brand: brandPick.value })
    if (!mine()) return
    data.value = got
    error.value = ''
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
// a new filter starts on page 1: the page's own watcher reads it then, once
function firstPage() { if (filter.page !== 1) filter.page = 1; else void loadList() }
async function loadChat(fresh = false) {
  const id = selectedId.value
  if (!id) { current.value = null; msgs.value = []; return }
  // another order picked: the conversation before leaves the screen now, not
  // when (or if) the next one's answer comes; a reading that failed left
  // order #12's messages, name and customer card under row #15 (review
  // 21f1e0c F10a-19)
  if (current.value && current.value.order_id !== id) { current.value = null; msgs.value = []; cc.value = null; cm.value = null }
  const after = fresh || current.value?.order_id !== id ? 0 : msgs.value[msgs.value.length - 1]?.id ?? 0
  try {
    const v = await storeRiderChat(bid, id, after, after ? current.value?.now ?? 0 : 0)
    if (selectedId.value !== id) return
    if (after === 0) msgs.value = v.messages
    else {
      const seen = new Set(msgs.value.map(m => m.id))
      // recalled and reacted to since the last read (review 58fcf7d L40)
      const changed = new Map((v.changed ?? []).map(m => [m.id, m]))
      msgs.value = [...msgs.value.map(m => changed.get(m.id) ?? m), ...v.messages.filter(m => !seen.has(m.id))]
      if (v.translations) for (const m of msgs.value) if (v.translations[m.id]) m.tr = v.translations[m.id]
    }
    current.value = v
    error.value = ''
  } catch (e) { if (selectedId.value === id) error.value = (e as Error).message }
}

let qTimer: number | undefined
watch(() => filter.q, () => { clearTimeout(qTimer); qTimer = window.setTimeout(firstPage, 300) })
watch(() => [filter.state, filter.missed, filter.rider, brandPick.value], firstPage)
watch(() => filter.page, () => void loadList())
watch(selectedId, id => { infoOpen.value = false; void loadChat(true); if (!id) void loadCounts() })
watch(brandPick, () => void loadCounts())

let timer: number | undefined
onMounted(() => {
  document.title = t('rcd.nav')
  void loadList(); void loadChat(true); void loadCounts()
  timer = window.setInterval(() => {
    if (document.hidden) return
    void loadList(); void loadChat(); void loadCounts()
  }, 8000)
})
onBeforeUnmount(() => { clearInterval(timer); clearTimeout(qTimer) })

// the customer's picture opens their card (docs/PROFILE_MOMENTS_DESIGN.md §8.1)
const cc = ref<{ x: number; y: number } | null>(null), cm = ref<{ ours: boolean; card: CustomerCardData } | null>(null)
function openCard(e: Event) {
  if (!current.value?.customer?.id) return
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  cc.value = { x: r.right, y: r.top }
}
watch(selectedId, () => { cc.value = null; cm.value = null })
function pick(c: RiderChatRow) { void router.push({ query: { order: c.order_id } }) }
// a person's round picture: the first letter, in a colour of their own (the
// customer messages' avatars); the rows know a customer by name only
function letter(name: string | undefined) { const n = (name ?? '').trim(); return n ? [...n][0].toUpperCase() : '?' }
function nameId(name: string | undefined) { let h = 0; for (const ch of name ?? '') h = (h * 31 + ch.codePointAt(0)!) >>> 0; return h }
const custColour = (name: string | undefined) => avaColour(nameId(name))
// a conversation's state as an order chip's colour: going (amber), delivered (green), closed (grey)
const tone = (st: string) => st === 'open' ? 'done' : st === 'closed' ? 'gone' : ''
function state(c: { state: string; closes_at: string | null }) {
  return c.state === 'open' && c.closes_at ? t('rcd.st_open', { t: day(c.closes_at) }) : t('rcd.st_' + c.state)
}
const row = computed(() => data.value?.chats.find(c => c.order_id === selectedId.value))
const curKey = computed(() => { const v = current.value; return !v ? '' : v.delivering ? 'delivering' : v.open ? 'open' : 'closed' })
const curState = computed(() => {
  const v = current.value
  if (!v) return ''
  return state({ state: curKey.value, closes_at: v.closes_at })
})
const custName = computed(() => current.value?.customer?.name || t('rc.customer'))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page msg-page rcd-page" :class="{ picked: !!selectedId }">
    <div class="ox-head ms-pagehead dk-pagehead">
      <div class="dk-title"><h1>{{ t('rcd.nav') }}</h1><p>{{ t('rcd.sub') }}</p></div>
      <div class="dk-acts">
        <button v-if="counts?.missed" type="button" class="dk-pill red" data-testid="rcd-pill-missed" @click="setTab('missed')">{{ t('rcd.pill_missed', { n: counts.missed }) }}</button>
        <button v-if="counts?.active" type="button" class="dk-pill amber dk-hide-phone" data-testid="rcd-pill-active" @click="setTab('active')">{{ t('rcd.pill_active', { n: counts.active }) }}</button>
      </div>
    </div>
    <div class="msgs dk-one rcd" :class="{ picked: !!selectedId, info: !!(current && selectedId) }" data-testid="rider-chats-page">
      <aside class="ms-list">
        <div class="ms-search rcd-search">
          <label class="ox-search"><input v-model="filter.q" type="search" :placeholder="t('rcd.search')" data-testid="rcd-search" /></label>
          <select v-if="data?.riders?.length" v-model.number="filter.rider" class="rcd-rider" data-testid="rcd-f-rider" :aria-label="t('rcd.f_rider')">
            <option :value="0">{{ t('rcd.f_rider') }}</option>
            <option v-for="r in data.riders" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select>
        </div>
        <div class="dk-tabs" role="tablist">
          <button type="button" role="tab" :class="{ on: tab === 'all' }" :aria-selected="tab === 'all'" data-testid="rcd-f-all" @click="setTab('all')">{{ t('rcd.f_all') }}</button>
          <button type="button" role="tab" :class="{ on: tab === 'active' }" :aria-selected="tab === 'active'" data-testid="rcd-f-active" @click="setTab(tab === 'active' ? 'all' : 'active')">{{ t('rcd.f_active') }}</button>
          <button type="button" role="tab" :class="{ on: tab === 'missed' }" :aria-selected="tab === 'missed'" data-testid="rcd-f-missed" @click="setTab(tab === 'missed' ? 'all' : 'missed')">{{ t('rcd.f_missed2') }}<b v-if="counts?.missed">{{ counts.missed }}</b></button>
          <button type="button" role="tab" :class="{ on: tab === 'closed' }" :aria-selected="tab === 'closed'" data-testid="rcd-f-closed" @click="setTab(tab === 'closed' ? 'all' : 'closed')">{{ t('rcd.f_closed') }}</button>
        </div>
        <div v-if="multiBrand()" class="ms-brands"><BrandSeg v-model="brandPick" :brands="brandsHere()" all data-testid="rcd-brand" /></div>
        <div v-if="data && !data.chats.length" class="ms-empty" data-testid="rcd-empty">{{ t('rcd.none') }}</div>
        <button v-for="c in data?.chats ?? []" :key="c.order_id" type="button" class="ms-row dk-row" :class="{ on: c.order_id === selectedId }" data-testid="rcd-row" :data-order="c.public_no" @click="pick(c)">
          <span class="rcd-pair" aria-hidden="true">
            <span class="dk-ava" :style="{ background: custColour(c.customer) }">{{ letter(c.customer || t('rc.customer')) }}</span>
            <i :style="{ background: avaColour(c.rider_id) }">{{ letter(c.rider) }}</i>
          </span>
          <span class="grow">
            <span class="dk-r1"><span class="nm">{{ c.customer || t('rc.customer') }}<small>↔ {{ c.rider }}</small></span><time>{{ day(c.last_at) }}</time></span>
            <span class="dk-r2"><span class="last">{{ deskLastLine(c) }}</span></span>
            <span class="dk-r3">
              <i class="dk-chip ord" :class="tone(c.state)" data-testid="rcd-state" :data-state="c.state"><b>#{{ c.public_no }}</b>{{ state(c) }}</i>
              <i v-if="c.missed" class="dk-chip rcd-missed" data-testid="rcd-missed">{{ t('rcd.missed_n', { n: c.missed }) }}</i>
            </span>
          </span>
        </button>
        <OxPager :page="filter.page" :pages="pages" @go="p => filter.page = p" />
      </aside>

      <section class="ms-chat dk-cream rcd-chat">
        <div v-if="error" class="banner bad" style="margin:12px" data-testid="rcd-error">{{ error }}</div>
        <div v-if="!selectedId" class="dk-welcome" data-testid="rcd-welcome">
          <div class="in">
            <span class="ic"><DeskIcon name="chat" :size="40" /></span>
            <h3>{{ t('rcd.pick') }}</h3><p>{{ t('rcd.readonly') }}</p>
            <div v-if="counts" class="dk-tiles">
              <button type="button" class="dk-tile amber" :class="{ zero: !counts.active }" data-testid="rcd-tile-active" @click="setTab('active')"><b>{{ counts.active }}</b><span>{{ t('rcd.w_active') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button type="button" class="dk-tile red" :class="{ zero: !counts.missed }" data-testid="rcd-tile-missed" @click="setTab('missed')"><b>{{ counts.missed }}</b><span>{{ t('rcd.w_missed') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button type="button" class="dk-tile" :class="{ zero: !counts.closed }" data-testid="rcd-tile-closed" @click="setTab('closed')"><b>{{ counts.closed }}</b><span>{{ t('rcd.w_closed') }}</span><i>{{ t('cmx.go') }}</i></button>
            </div>
          </div>
        </div>
        <template v-else-if="current">
          <header class="ms-head dk-head rcd-head">
            <button type="button" class="dk-back" data-testid="rcd-back" :aria-label="t('back')" @click="router.push({ query: {} })"><DeskIcon name="back" :size="22" /></button>
            <span class="rcd-pair">
              <span class="dk-ava" :class="{ 'cc-tap': !!current.customer?.id }" :role="current.customer?.id ? 'button' : undefined" :tabindex="current.customer?.id ? 0 : undefined" :aria-label="t('ccd.label')" :title="t('ccd.label')"
                :style="{ background: custColour(current.customer?.name) }" data-testid="rcd-head-ava" @click="openCard" @keydown.enter.prevent="openCard" @keydown.space.prevent="openCard">{{ letter(custName) }}</span>
              <i :style="{ background: avaColour(row?.rider_id ?? 0) }">{{ letter(current.rider?.name) }}</i>
            </span>
            <span class="dk-ttl">
              <b data-testid="rcd-title">{{ custName }}<small>↔ {{ current.rider?.name }}</small></b>
              <span class="dk-l2"><span>{{ t('rcd.stat_msgs', { a: stats.customer, b: stats.rider }) }}</span><span v-if="stats.calls" :class="{ bad: stats.missed > 0 }">{{ t('rcd.stat_calls', { n: stats.calls, m: stats.missed }) }}</span></span>
            </span>
            <button type="button" class="dk-ib ms-info-open" data-testid="rcd-info-open" :title="t('rcd.people')" :aria-label="t('rcd.people')" @click="infoOpen = !infoOpen"><DeskIcon name="user" :size="18" /></button>
          </header>
          <component :is="can('order.view') ? 'router-link' : 'div'" class="dk-ostrip" :to="can('order.view') ? { path: '/merchant/orders', query: { order: current.order_id } } : undefined" data-testid="rcd-strip">
            <span class="k">{{ t('rcd.order') }}</span><b>#{{ current.public_no }}</b><span class="st" :class="tone(curKey)">{{ curState }}</span>
            <span class="txt">{{ row?.store || current.store }}</span>
            <span v-if="can('order.view')" class="go">{{ t('rcd.view_order') }} ›</span>
          </component>
          <RiderChatLog :messages="msgs" :customer="custName" :rider="current.rider?.name || ''" :side="stickerSide" :stickers="current.stickers" />
          <div class="rcd-note" data-testid="rcd-readonly">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></svg>
            <span>{{ can('chat.reply') ? t('rcd.readonly_short') : t('rcd.readonly') }}</span>
            <router-link v-if="can('chat.reply')" class="dk-hbtn" :to="{ path: '/merchant/messages', query: { order: current.order_id } }">{{ t('rcd.contact_short') }} ›</router-link>
          </div>
        </template>
      </section>

      <div v-if="current && selectedId && infoOpen" class="ms-info-mask" @click="infoOpen = false"></div>
      <aside v-if="current && selectedId" class="ms-info dk-info rcd-info" :class="{ open: infoOpen }" data-testid="rcd-info">
        <div class="ms-info-top"><h4>{{ t('rcd.people') }}</h4><button type="button" class="btn link small" @click="infoOpen = false">{{ t('close') }}</button></div>
        <div class="dk-card">
          <div class="dk-who"><span class="dk-ava" :class="{ 'cc-tap': !!current.customer?.id }" :role="current.customer?.id ? 'button' : undefined" :tabindex="current.customer?.id ? 0 : undefined"
            :style="{ background: custColour(current.customer?.name) }" data-testid="rcd-customer-ava" @click="openCard" @keydown.enter="openCard">{{ letter(custName) }}</span>
            <div><small>{{ t('rcd.customer') }}</small><b>{{ custName }}</b><small v-if="current.customer?.phone" data-testid="rcd-customer-phone">{{ current.customer.phone }}</small></div></div>
          <router-link v-if="can('chat.reply')" class="rcd-lnk" data-testid="rcd-contact" :to="{ path: '/merchant/messages', query: { order: current.order_id } }">{{ t('rcd.contact_customer') }} ›</router-link>
        </div>
        <div class="dk-card">
          <div class="dk-who"><span class="dk-ava" :style="{ background: avaColour(row?.rider_id ?? 0) }">{{ letter(current.rider?.name) }}</span>
            <div><small>{{ t('rcd.rider') }}</small><b>{{ current.rider?.name }}</b><small v-if="current.rider?.phone">{{ current.rider.phone }}</small></div></div>
          <a v-if="current.rider?.phone" class="rcd-lnk" :href="`tel:${current.rider.phone}`" data-testid="rcd-call-rider">{{ t('rcd.call_rider') }} ›</a>
        </div>
        <section class="dk-sec">
          <h4>{{ t('rcd.order') }}</h4>
          <component :is="can('order.view') ? 'router-link' : 'div'" class="dk-ocard" :to="can('order.view') ? { path: '/merchant/orders', query: { order: current.order_id } } : undefined" data-testid="rcd-view-order">
            <span class="r1"><b>#{{ current.public_no }}</b></span>
            <span class="st" :class="tone(curKey)" data-testid="rcd-info-state">{{ curState }}</span>
            <span class="small muted">{{ row?.store || current.store }}</span>
            <span v-if="can('order.view')" class="go">{{ t('rcd.view_order') }} ›</span>
          </component>
        </section>
        <section class="dk-sec">
          <h4>{{ t('rcd.stats') }}</h4>
          <div class="dk-stats rcd-stats" data-testid="rcd-stats">
            <div><b>{{ stats.customer }}</b><span>{{ t('rcd.s_customer') }}</span></div>
            <div><b>{{ stats.rider }}</b><span>{{ t('rcd.s_rider') }}</span></div>
            <div><b>{{ stats.calls }}</b><span>{{ t('rcd.s_calls') }}</span></div>
            <div><b :class="{ red: stats.missed > 0 }">{{ stats.missed }}</b><span>{{ t('rcd.s_missed') }}</span></div>
          </div>
        </section>
      </aside>
    </div>
  </div>
  <CustomerCard v-if="cc && current?.customer?.id" :bid="bid" :cid="current.customer.id" from="rider" :ref-id="current.order_id" :name="custName" :at="cc"
    @close="cc = null" @moments="(o, c) => { cc = null; cm = { ours: o, card: c } }" />
  <CustomerMoments v-if="cm && current?.customer?.id" :bid="bid" :cid="current.customer.id" from="rider" :ref-id="current.order_id" :card="cm.card" :ours="cm.ours" @close="cm = null" />
  </div>
</template>

<style>
/* The rider chats page in the customer messages' look: the columns, rows,
   title, order strip and details are the shared dk- parts (chat/deskpage.css). */
.rcd-search { display: flex; gap: 8px; align-items: center; }
.rcd-search .ox-search { flex: 1; min-width: 0; }
.rcd-rider { flex: none; font: inherit; font-size: 13px; height: 38px; padding: 0 4px; border: 1px solid var(--line); border-radius: 10px; background: #fff; color: #5b4636; max-width: 92px; }
/* the customer, with the rider's small circle at the corner */
.rcd-pair { position: relative; flex: none; display: grid; }
.rcd-pair > i { position: absolute; inset-inline-end: -4px; bottom: -4px; width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; color: #fff; font-size: 11px; font-style: normal; font-weight: 700; box-shadow: 0 0 0 2px var(--card); }
.ms-row.on .rcd-pair > i { box-shadow: 0 0 0 2px var(--pink); }
.dk-head .rcd-pair > i { width: 19px; height: 19px; font-size: 10px; }
.dk-chip.rcd-missed { background: #fde8e7; color: #b42318; }
.rcd-head .dk-l2 .bad { color: #b42318; }
a.dk-ostrip { text-decoration: none; }
div.dk-ostrip { cursor: default; }
.dk-ostrip .st.done { color: #1f7a46; } .dk-ostrip .st.gone, .dk-ocard .st.gone { color: #7b6657; }
.dk-ocard .st.done { color: #1f7a46; }
.rcd-chat .cp-list { flex: 1; min-height: 0; overflow-y: auto; }
.rcd-note { flex: none; display: flex; gap: 10px; align-items: center; background: var(--card); border-top: 1px solid var(--line); color: #6b5a4c; padding: 10px 16px calc(10px + env(safe-area-inset-bottom)); font-size: 13px; }
.rcd-note > svg { flex: none; color: #a8927f; }
.rcd-note > span { flex: 1; min-width: 0; }
.rcd-note .dk-hbtn { flex: none; text-decoration: none; }
.rcd-info .dk-card { gap: 8px; }
.rcd-info .dk-who .dk-ava { width: 44px; height: 44px; font-size: 17px; }
.rcd-lnk { color: var(--brand); font-size: 13.5px; font-weight: 600; text-decoration: none; padding-inline-start: 56px; }
.rcd-stats b.red { color: #d14a2c; }
</style>
