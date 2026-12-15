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
  } catch (e) { error.value = (e as Error).message }
}

let qTimer: number | undefined
watch(() => filter.q, () => { clearTimeout(qTimer); qTimer = window.setTimeout(firstPage, 300) })
watch(() => [filter.state, filter.missed, filter.rider, brandPick.value], firstPage)
watch(() => filter.page, () => void loadList())
watch(selectedId, () => void loadChat(true))

let timer: number | undefined
onMounted(() => {
  document.title = t('rcd.nav')
  void loadList(); void loadChat(true)
  timer = window.setInterval(() => {
    if (document.hidden) return
    void loadList(); void loadChat()
  }, 8000)
})
onBeforeUnmount(() => { clearInterval(timer); clearTimeout(qTimer) })

function pick(c: RiderChatRow) { void router.push({ query: { order: c.order_id } }) }
function state(c: { state: string; closes_at: string | null }) {
  return c.state === 'open' && c.closes_at ? t('rcd.st_open', { t: day(c.closes_at) }) : t('rcd.st_' + c.state)
}
const row = computed(() => data.value?.chats.find(c => c.order_id === selectedId.value))
const curState = computed(() => {
  const v = current.value
  if (!v) return ''
  return state({ state: v.delivering ? 'delivering' : v.open ? 'open' : 'closed', closes_at: v.closes_at })
})
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page rcd-page">
    <div class="ox-head">
      <div><h1>{{ t('rcd.nav') }}</h1><p class="ox-sub">{{ t('rcd.sub') }}</p></div>
    </div>
    <div class="rcd" :class="{ picked: !!selectedId }" data-testid="rider-chats-page">
      <aside class="rcd-list">
        <div class="rcd-search"><label class="ox-search"><input v-model="filter.q" type="search" :placeholder="t('rcd.search')" data-testid="rcd-search" /></label></div>
        <div class="rcd-filters ox-chips">
          <button :class="{ on: !filter.state && !filter.missed }" data-testid="rcd-f-all" @click="filter.state = ''; filter.missed = false">{{ t('rcd.f_all') }}</button>
          <button :class="{ on: filter.state === 'active' }" data-testid="rcd-f-active" @click="filter.state = filter.state === 'active' ? '' : 'active'">{{ t('rcd.f_active') }}</button>
          <button :class="{ on: filter.state === 'closed' }" data-testid="rcd-f-closed" @click="filter.state = filter.state === 'closed' ? '' : 'closed'">{{ t('rcd.f_closed') }}</button>
          <button :class="{ on: filter.missed }" data-testid="rcd-f-missed" @click="filter.missed = !filter.missed">{{ t('rcd.f_missed') }}</button>
          <select v-if="data?.riders?.length" v-model.number="filter.rider" class="rcd-rider" data-testid="rcd-f-rider">
            <option :value="0">{{ t('rcd.f_rider') }}</option>
            <option v-for="r in data.riders" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select>
        </div>
        <div v-if="multiBrand()" class="rcd-brands"><BrandSeg v-model="brandPick" :brands="brandsHere()" all data-testid="rcd-brand" /></div>
        <div v-if="data && !data.chats.length" class="rcd-empty" data-testid="rcd-empty">{{ t('rcd.none') }}</div>
        <button v-for="c in data?.chats ?? []" :key="c.order_id" class="rcd-row" :class="{ on: c.order_id === selectedId }" data-testid="rcd-row" :data-order="c.public_no" @click="pick(c)">
          <span class="row between"><b>#{{ c.public_no }}</b><span class="small muted">{{ day(c.last_at) }}</span></span>
          <span class="small">{{ c.customer || t('rc.customer') }} ↔ {{ c.rider }}</span>
          <span class="last">{{ deskLastLine(c) }}</span>
          <span class="row tags"><span class="tag" :class="{ ok: c.state === 'delivering', warn: c.state === 'open' }" data-testid="rcd-state" :data-state="c.state">{{ state(c) }}</span>
            <span v-if="c.missed" class="tag bad" data-testid="rcd-missed">{{ t('rcd.missed_n', { n: c.missed }) }}</span></span>
        </button>
        <OxPager :page="filter.page" :pages="pages" @go="p => filter.page = p" />
      </aside>
      <section class="rcd-chat">
        <div v-if="error" class="banner bad" style="margin:12px" data-testid="rcd-error">{{ error }}</div>
        <div v-if="!selectedId" class="rcd-empty">{{ t('rcd.pick') }}</div>
        <template v-else-if="current">
          <header class="rcd-head">
            <button class="btn link rcd-back" data-testid="rcd-back" @click="router.push({ query: {} })">‹ {{ t('back') }}</button>
            <b data-testid="rcd-title">#{{ current.public_no }} · {{ current.customer?.name || t('rc.customer') }} ↔ {{ current.rider?.name }}</b>
            <span class="small muted">{{ curState }}</span>
          </header>
          <RiderChatLog :messages="msgs" :customer="current.customer?.name || t('rc.customer')" :rider="current.rider?.name || ''" :side="stickerSide" :stickers="current.stickers" />
          <div class="rcd-note" data-testid="rcd-readonly">{{ t('rcd.readonly') }}</div>
        </template>
      </section>
      <aside v-if="current && selectedId" class="rcd-info" data-testid="rcd-info">
        <h4>{{ t('rcd.order') }}</h4>
        <div class="rcd-card">
          <b>#{{ current.public_no }}</b>
          <span class="small muted">{{ row?.store || current.store }}</span>
          <span class="small" data-testid="rcd-info-state">{{ curState }}</span>
          <router-link v-if="can('order.view')" class="lnk" data-testid="rcd-view-order" :to="{ path: '/merchant/orders', query: { order: current.order_id } }">{{ t('rcd.view_order') }} ›</router-link>
        </div>
        <h4>{{ t('rcd.customer') }}</h4>
        <div class="rcd-card">
          <b>{{ current.customer?.name || t('rc.customer') }}</b>
          <span v-if="current.customer?.phone" class="small muted" data-testid="rcd-customer-phone">{{ current.customer.phone }}</span>
          <router-link v-if="can('chat.reply')" class="lnk" data-testid="rcd-contact" :to="{ path: '/merchant/messages', query: { order: current.order_id } }">{{ t('rcd.contact_customer') }} ›</router-link>
        </div>
        <h4>{{ t('rcd.rider') }}</h4>
        <div class="rcd-card">
          <b>{{ current.rider?.name }}</b>
          <a v-if="current.rider?.phone" class="lnk" :href="`tel:${current.rider.phone}`" data-testid="rcd-call-rider">{{ t('rcd.call_rider') }} {{ current.rider.phone }}</a>
        </div>
        <h4>{{ t('rcd.stats') }}</h4>
        <div class="rcd-card small" data-testid="rcd-stats">
          <span>{{ t('rcd.stat_msgs', { a: stats.customer, b: stats.rider }) }}</span>
          <span>{{ t('rcd.stat_calls', { n: stats.calls, m: stats.missed }) }}</span>
        </div>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.rcd-page { grid-template-rows: auto minmax(0, 1fr); height: calc(100dvh - var(--shell-top, 0px)); }
.rcd { display: grid; grid-template-columns: 320px minmax(0, 1fr); gap: 14px; min-height: 0; }
.rcd.picked:has(.rcd-info) { grid-template-columns: 320px minmax(0, 1fr) 260px; }
.rcd > * { background: var(--card); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; min-width: 0; }
.rcd-list { overflow-y: auto; }
.rcd-search { padding: 12px 12px 8px; } .rcd-search .ox-search { max-width: none; display: block; }
.rcd-filters { padding: 2px 12px 10px; border-bottom: 1px solid var(--line); }
.rcd-rider { font: inherit; font-size: 13.5px; padding: 5px 8px; border: 1px solid var(--line); border-radius: 999px; background: #fff; max-width: 150px; }
.rcd-brands { padding: 8px 12px; border-bottom: 1px solid var(--line); overflow-x: auto; }
.rcd-row { display: grid; gap: 3px; padding: 12px; border: 0; border-bottom: 1px solid #f0e6d8; border-inline-start: 3px solid transparent; background: none; width: 100%; text-align: start; cursor: pointer; color: var(--ink); font: inherit; }
.rcd-row:hover { background: #fbf4ea; }
.rcd-row.on { background: var(--pink); border-inline-start-color: var(--brand); }
.rcd-row .last { color: var(--muted); font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.rcd-row .tags { gap: 6px; justify-content: flex-start; }
.rcd-empty { color: var(--muted); text-align: center; padding: 48px 20px; font-size: 14px; }
.rcd-chat { display: flex; flex-direction: column; min-height: 0; background: #f3ece1; }
.rcd-chat .cp-list { flex: 1; min-height: 0; overflow-y: auto; }
.rcd-head { background: var(--card); border-bottom: 1px solid var(--line); padding: 12px 16px; display: flex; flex-wrap: wrap; gap: 12px; align-items: baseline; flex: none; }
.rcd-back { display: none; }
.rcd-note { flex: none; background: #fff7d6; color: #7a5b00; border-top: 1px solid #f1df9a; padding: 10px 16px; font-size: 13.5px; }
.rcd-info { padding: 4px 16px 16px; overflow-y: auto; display: grid; gap: 6px; align-content: start; }
.rcd-info h4 { margin: 14px 0 2px; font-size: 14px; color: #2f1810; font-weight: 700; }
.rcd-card { background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 4px; }
.rcd-info .lnk { color: var(--brand); font-size: 14px; }
@media (max-width: 1100px) { .rcd.picked:has(.rcd-info) { grid-template-columns: 300px minmax(0, 1fr); } .rcd-info { display: none; } }
@media (max-width: 760px) {
  .rcd, .rcd.picked:has(.rcd-info) { grid-template-columns: minmax(0, 1fr); }
  .rcd.picked .rcd-list { display: none; }
  .rcd:not(.picked) .rcd-chat { display: none; }
  .rcd-back { display: inline; }
}
</style>
