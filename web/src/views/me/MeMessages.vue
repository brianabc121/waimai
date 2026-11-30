<script setup lang="ts">
// The message box. "Chats" are the conversations with stores; "notices" are
// order updates, answers from the platform and wallet changes.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { customerChats, day, lastLine, listen, connect, type ChatThread } from '../../chat'
import '../../cardSends'
import { riderChats, riderLastLine, type RiderChatCard } from '../../riderChat'
import { groupLastLine, myGroups, type MyGroup } from '../../groups'
import { t } from '../../i18n'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import { dateTime, describe, me, messageText, myMessages, readMessages, type Message } from './me'
import { clip, clipView, currentClip, dropClip } from '../../cardClip'
import { cardKey, lookCards, pasteTargets, type CardView, type PasteTarget } from '../../cards'
import { loadCustomer } from '../../customer'
import CardMessage from '../chat/CardMessage.vue'
import { brandName, myApplications, statusName, type MyApplication } from '../../jobs'
import { dealLast, myDeals, phaseName, type DealRow } from '../../market'

const route = useRoute(), router = useRouter()

// ---- chats ----
const tab = ref<'chats' | 'notices'>(route.query.tab === 'notices' ? 'notices' : 'chats')
const chats = ref<ChatThread[] | null>(null), chatOn = ref(true)
const riders = ref<RiderChatCard[]>([]) // the conversations with riders, one per order
const support = ref<ChatThread | null>(null) // the conversation with platform support, kept on top
// the customer groups (docs/CUSTOMER_GROUP_DESIGN.md §8.5): new messages grey and counted nowhere, an @ or an answer red
const groups = ref<MyGroup[]>([])
// the conversations of job applications (docs/SECONDHAND_JOBS_DESIGN.md §5.3): those of the last 30 days
const apps = ref<MyApplication[]>([])
const recentApp = (a: MyApplication) => a.thread_id > 0 && (a.unread > 0 || Date.now() - new Date(a.last_at).getTime() < 30 * 86400000)
// the conversations of listings, buying and selling (§6.4)
const deals = ref<DealRow[]>([])
async function loadChats() {
  try {
    const [r, rc, gs, ja, md] = await Promise.all([customerChats(), riderChats('customer').catch(() => ({ chats: [] as RiderChatCard[] })),
      myGroups().catch(() => ({ groups: groups.value })), myApplications().catch(() => ({ applications: [] as MyApplication[] })),
      myDeals().catch(() => ({ deals: [] as DealRow[] }))])
    chats.value = r.chats; chatOn.value = r.enabled; support.value = r.support; riders.value = rc.chats; groups.value = gs.groups
    apps.value = ja.applications.filter(recentApp)
    deals.value = md.deals
    const appUnread = apps.value.reduce((n, a) => n + a.unread, 0) + deals.value.reduce((n, d) => n + d.unread, 0)
    if (me.profile) me.profile.chat_unread = r.chats.reduce((n, c) => n + c.unread, 0) + (r.support?.unread ?? 0) + rc.chats.reduce((n, c) => n + c.unread, 0) +
      gs.groups.filter(g => g.alert).length + appUnread
    // Open on the notices where chat is not set up, and where only they have something new.
    const unread = r.chats.some(c => c.unread > 0) || !!r.support?.unread || rc.chats.some(c => c.unread > 0) || gs.groups.some(g => g.alert) || appUnread > 0, chats0 = first
    first = false
    // a card copied a moment ago keeps the chats open, where it is pasted
    if (!route.query.tab && !tabPicked && chats0 && !currentClip() && ((!r.enabled && !r.chats.length && !rc.chats.length && !gs.groups.length && !apps.value.length && !deals.value.length) || (!unread && (me.profile?.unread ?? 0) > 0))) tab.value = 'notices'
  } catch (e) { error.value = describe(e) }
}
let tabPicked = false, first = true
function pickTab(v: 'chats' | 'notices') { tabPicked = true; tab.value = v; void router.replace({ query: { tab: v } }) }
// A message that arrives while the list is open moves its store to the top.
let stop = () => {}, timer = 0
onMounted(() => {
  stop = listen(() => void loadChats())
  timer = window.setInterval(() => { if (document.visibilityState === 'visible') void loadChats() }, 30000)
})
onBeforeUnmount(() => { stop(); clearInterval(timer) })

// ---- the card copied a moment ago (docs/CARD_MESSAGE_DESIGN.md §6.6.3) ----
// Only what this app remembered, never the system clipboard. The rows that
// can take it get a "paste" button; the card's own store, when the customer
// has not talked to it, gets a row of its own.
const targets = ref<PasteTarget[]>([]), clipViews = ref<Record<string, CardView>>({})
async function loadClip() {
  await loadCustomer()
  const c = currentClip()
  targets.value = []
  if (!c) return
  clipViews.value = { [cardKey(c.card)]: clipView(c) }
  try {
    const [r, l] = await Promise.all([pasteTargets(c.card), lookCards({ kind: 'customer' }, [c.card], []).catch(() => null)])
    targets.value = r.targets
    if (l?.cards[0]) clipViews.value = { [cardKey(c.card)]: l.cards[0] }
  } catch { /* the bar shows without buttons */ }
}
const canPaste = (slug: string) => !!clip.now && chatOn.value && targets.value.some(x => x.kind === 'store' && x.slug === slug)
const supportTakes = () => !!clip.now && chatOn.value && targets.value.some(x => x.kind === 'support')
const newStores = () => clip.now && chatOn.value ? targets.value.filter(x => x.kind === 'store' && x.new) : []
function paste(to: string) { void router.push(to === 'support' ? '/me/support/chat?paste=1' : `/chat/${to}?paste=1`) }
function closeClip() { dropClip(); targets.value = [] }
onMounted(() => void loadClip())

// ---- notices ----
const list = ref<Message[] | null>(null)
const more = ref(false), error = ref('')
async function load(reset = false) {
  try {
    const r = await myMessages(reset ? 0 : list.value?.length ?? 0)
    list.value = reset ? r.messages : [...(list.value ?? []), ...r.messages]
    more.value = r.more
  } catch (e) { error.value = describe(e) }
}
watch(() => me.profile?.id, async id => {
  if (!id) return
  void load(true)
  await loadChats()
  if (chatOn.value) void connect().catch(() => null)
}, { immediate: true })

async function open(m: Message) {
  if (!m.read) {
    m.read = true
    if (me.profile) me.profile.unread = Math.max(0, me.profile.unread - 1)
    await readMessages(m.id).catch(() => null)
  }
  if (m.link.startsWith('/') && !m.link.startsWith('//')) void router.push(m.link)
}
async function readAll() {
  await readMessages().catch(() => null)
  list.value?.forEach(m => { m.read = true })
  if (me.profile) me.profile.unread = 0
}
</script>

<template>
  <MePage :title="t('mm.title')">
    <template #right><button v-if="tab === 'notices' && me.profile?.unread" class="btn link small" data-testid="msg-read-all" @click="readAll">{{ t('mm.read_all') }}</button>
      <router-link v-else-if="tab === 'chats' && me.profile" to="/me/message-settings" class="btn link small" data-testid="msg-settings">{{ t('mst.title') }}</router-link></template>
    <MeIntro :title="t('mi.msg')" :sub="t('mi.msg_sub')" :icon="'M12 4.5c4.7 0 8.5 3.1 8.5 7s-3.8 7-8.5 7c-1 0-2-.15-2.9-.4L5 20l.9-3.3C4.4 15.4 3.5 13.6 3.5 11.5c0-3.9 3.8-7 8.5-7zM8.5 11.5h.01M12 11.5h.01M15.5 11.5h.01'" />
    <div class="mtabs" role="tablist">
      <button role="tab" :class="{ on: tab === 'chats' }" data-testid="msg-tab-chats" @click="pickTab('chats')">{{ t('ch.tab_chats') }}
        <i v-if="me.profile?.chat_unread" data-testid="msg-chats-unread">{{ me.profile.chat_unread > 99 ? '99+' : me.profile.chat_unread }}</i></button>
      <button role="tab" :class="{ on: tab === 'notices' }" data-testid="msg-tab-notices" @click="pickTab('notices')">{{ t('ch.tab_notices') }}
        <i v-if="me.profile?.unread" data-testid="msg-notices-unread">{{ me.profile.unread > 99 ? '99+' : me.profile.unread }}</i></button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="tab === 'chats'">
      <div v-if="riders.length" class="card clist" data-testid="rider-chats">
        <router-link v-for="c in riders" :key="c.order_id" :to="`/chat/rider/${c.token}`" class="crow" data-testid="rider-chat-row">
          <span class="me-logo rd"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="17" r="3" /><circle cx="18" cy="17" r="3" /><path d="M6 17l3.500-7h5l3.500 7M9.500 10 8 7H5.500M14.500 10l1-3h2.500" /></svg></span>
          <span class="grow">
            <span class="row between"><b>{{ c.peer || t('rc.rider') }}</b><span class="small muted">{{ day(c.last_at) }}</span></span>
            <span class="row between"><span class="last">{{ riderLastLine(c, 'customer') }}</span><i v-if="c.unread" class="num" data-testid="rider-chat-row-unread">{{ c.unread > 99 ? '99+' : c.unread }}</i></span>
            <span class="tag" :class="c.open ? 'warn' : ''">{{ t('rc.rider') }} · {{ c.store }} · #{{ c.public_no }}<template v-if="!c.open"> · {{ t('rc.closed_short') }}</template></span>
          </span>
        </router-link>
      </div>
      <div v-if="apps.length" class="card clist" data-testid="job-chats">
        <router-link v-for="a in apps" :key="a.id" :to="`/me/jobs/${a.id}`" class="crow" data-testid="job-chat-row">
          <span class="me-logo">{{ brandName(a.job.store.brand).slice(0, 1) }}</span>
          <span class="grow">
            <span class="row between"><b>{{ brandName(a.job.store.brand) }}</b><span class="small muted">{{ day(a.last_at) }}</span></span>
            <span class="row between"><span class="last">{{ a.last_text }}</span><i v-if="a.unread" class="num" data-testid="job-chat-unread">{{ a.unread > 99 ? '99+' : a.unread }}</i></span>
            <span class="tag info">{{ t('dl.apps') }} · {{ a.job.title }} · {{ statusName(a.status) }}</span>
          </span>
        </router-link>
      </div>
      <div v-if="deals.length" class="card clist" data-testid="listing-chats">
        <router-link v-for="d in deals" :key="d.id" :to="`/me/deals/${d.id}`" class="crow" data-testid="listing-chat-row" :data-side="d.side">
          <img v-if="d.listing.cover" :src="d.listing.cover.url" alt="" class="me-logo pic" />
          <span v-else class="me-logo">{{ [...d.other.name][0] }}</span>
          <span class="grow">
            <span class="row between"><b>{{ d.other.name }}</b><span class="small muted">{{ day(d.last_at) }}</span></span>
            <span class="row between"><span class="last">{{ dealLast(d.last_text) }}</span><i v-if="d.unread" class="num" data-testid="listing-chat-unread">{{ d.unread > 99 ? '99+' : d.unread }}</i></span>
            <span class="tag info">{{ t('xz.deals') }} · {{ d.listing.title }} · {{ d.side === 'seller' ? t('xz.you_seller') : phaseName(d.listing.phase) }}</span>
          </span>
        </router-link>
      </div>
      <div v-if="clip.now" class="card clipbar" data-testid="clip-bar">
        <div class="row between"><b>{{ t('cc.bar') }}</b><button type="button" class="btn link small" :aria-label="t('close')" data-testid="clip-bar-x" @click="closeClip">×</button></div>
        <CardMessage :refs="[clip.now.card]" :views="clipViews" viewer="customer" :mine="false" small />
        <span class="small muted">{{ t(targets.length && chatOn ? 'cc.pick_chat' : 'cc.no_chat') }}</span>
        <div v-for="x in newStores()" :key="x.slug" class="row between newrow" data-testid="clip-new-store">
          <span>{{ t('cc.new_store', { store: x.name ?? '' }) }}</span>
          <button type="button" class="btn small" data-testid="clip-paste" :data-slug="x.slug" @click="paste(x.slug ?? '')">{{ t('cc.paste') }}</button>
        </div>
      </div>
      <div v-if="groups.length" class="card clist" data-testid="group-rows">
        <router-link v-for="g in groups" :key="g.id" :to="`/groups/${g.id}`" class="crow" data-testid="group-row" :data-id="g.id">
          <span class="me-logo grp"><img v-if="g.brand.logo" :src="g.brand.logo" alt="" /><template v-else>{{ [...g.brand.name][0] }}</template><b>{{ t('grp.mark') }}</b></span>
          <span class="grow">
            <span class="row between"><b>{{ g.name }}<i class="promo">{{ t('grp.tag') }}</i></b><span class="small muted">{{ g.last_at ? day(g.last_at) : '' }}</span></span>
            <span class="row between"><span class="last"><em v-if="g.alert" class="alert" data-testid="group-row-alert">{{ t('grp.alert.' + g.alert) }}</em><em v-else-if="g.new_notice" class="alert">{{ t('grp.notice_new') }}</em>{{ groupLastLine(g.last_kind, g.last_text) }}</span>
              <i v-if="g.unread" class="num grey" data-testid="group-row-unread">{{ g.unread > 99 ? '99+' : g.unread }}</i></span>
          </span>
        </router-link>
      </div>
      <div v-if="chats && !chats.length && !support && !riders.length && !groups.length && !apps.length && !deals.length" class="card empty" data-testid="chats-empty">{{ t(chatOn ? 'ch.none' : 'ch.off') }}</div>
      <div v-if="chats?.length || support" class="card clist" data-testid="chats">
        <router-link v-if="support" to="/me/support/chat" class="crow" data-testid="chat-row-support">
          <span class="me-logo sp">{{ t('sp.ava') }}</span>
          <span class="grow">
            <span class="row between"><b>{{ t('sp.title') }}</b><button v-if="supportTakes()" type="button" class="btn small" data-testid="clip-paste" data-slug="support" @click.prevent.stop="paste('support')">{{ t('cc.paste') }}</button><span v-else class="small muted">{{ day(support.last_at) }}</span></span>
            <span class="row between"><span class="last">{{ lastLine(support, 'customer') }}</span><i v-if="support.unread" class="num" data-testid="chat-row-unread">{{ support.unread > 99 ? '99+' : support.unread }}</i></span>
          </span>
        </router-link>
        <router-link v-for="c in chats" :key="c.id" :to="`/chat/${c.slug}`" class="crow" data-testid="chat-row" :data-slug="c.slug">
          <span class="me-logo">{{ (c.store_name ?? '').slice(0, 1) }}</span>
          <span class="grow">
            <span class="row between"><b>{{ c.store_name }}<i v-if="c.promo" class="promo" data-testid="chat-row-promo">{{ t('mst.promo_line') }}</i></b><button v-if="canPaste(c.slug ?? '')" type="button" class="btn small" data-testid="clip-paste" :data-slug="c.slug" @click.prevent.stop="paste(c.slug ?? '')">{{ t('cc.paste') }}</button><span v-else class="small muted">{{ day(c.last_at) }}</span></span>
            <span class="row between"><span class="last">{{ lastLine(c, 'customer') }}</span><i v-if="c.unread" class="num" data-testid="chat-row-unread">{{ c.unread > 99 ? '99+' : c.unread }}</i></span>
            <span v-if="c.order" class="tag warn">#{{ c.order.public_no }} {{ t('s.' + c.order.status) }}</span>
          </span>
        </router-link>
      </div>
      <p v-if="chats?.length || support" class="note" style="text-align:center">{{ t('ch.keep') }}</p>
    </template>
    <template v-else>
      <div v-if="list && !list.length" class="card empty" data-testid="msg-empty">{{ t('mm.none') }}</div>
      <button v-for="m in list ?? []" :key="m.id" class="card msg" :class="{ unread: !m.read }" data-testid="msg" :data-kind="m.kind" @click="open(m)">
        <div class="row between"><span class="tag" :class="m.kind === 'order' ? 'brand' : m.kind === 'wallet' ? 'ok' : 'info'">{{ t('mm.kind_' + m.kind) }}</span>
          <span class="small muted">{{ dateTime(m.created_at) }}</span></div>
        <b><i v-if="!m.read" class="dot"></i>{{ messageText(m).title }}</b>
        <p v-if="messageText(m).body" class="small muted" style="white-space:pre-wrap">{{ messageText(m).body }}</p>
      </button>
      <button v-if="more" class="btn block" @click="load()">{{ t('mm.load_more') }}</button>
    </template>
  </MePage>
</template>

<style scoped>
.msg { display: grid; gap: 6px; text-align: start; width: 100%; cursor: pointer; }
.msg b { font-size: 14px; font-weight: 600; } .msg:not(.unread) b { font-weight: 500; color: var(--muted); }
.mtabs { display: flex; gap: 6px; background: var(--paper); border-radius: 999px; padding: 4px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
.mtabs button { flex: 1; border: 0; background: none; padding: 6px 0; border-radius: 999px; color: var(--muted); font-size: 14px; cursor: pointer; }
.mtabs button.on { background: var(--gold); color: var(--red); font-weight: 600; }
.mtabs i, .crow .num { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #e5352b; color: #fff; font-size: 11px; font-style: normal; font-weight: 700; flex: none; vertical-align: 1px; }
.clist { padding: 0 14px; }
.crow { display: flex; gap: 10px; padding: 11px 0; border-bottom: 1px solid var(--line); color: var(--ink); align-items: flex-start; }
.crow:last-child { border-bottom: 0; }
.crow .grow { min-width: 0; display: grid; gap: 2px; }
.crow .promo { margin-inline-start: 6px; padding: 0 5px; border: 1px solid #e3c99b; border-radius: 4px; color: #a06a12; font-size: 10px; font-style: normal; font-weight: 400; vertical-align: 1px; }
.crow .last { color: var(--muted); font-size: 12px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.crow .tag { justify-self: start; }
.crow .btn.small, .clipbar .btn.small { flex: none; background: #fff; color: var(--red); border: 1px solid var(--red); }
.clipbar { display: grid; gap: 8px; border: 1px dashed var(--gold, #d9b25f); }
.clipbar b { font-size: 14px; }
.clipbar .newrow { gap: 8px; font-size: 13px; padding-top: 6px; border-top: 1px solid var(--line); }
.me-logo.sp { background: var(--red, #8b1a1a); color: var(--gold, #f3c86b); }
.me-logo.grp { position: relative; overflow: visible; background: var(--red, #8b1a1a); color: #fff; }
.me-logo.grp img { width: 100%; height: 100%; object-fit: cover; border-radius: inherit; }
.me-logo.grp b { position: absolute; inset-inline-end: -3px; bottom: -3px; background: var(--gold, #f3c86b); color: var(--red, #8b1a1a); font-size: 9px; line-height: 13px; padding: 0 3px; border-radius: 4px; }
.crow .num.grey { background: #c9bfb2; }
.crow .alert { font-style: normal; color: #d92d20; margin-inline-end: 4px; }
.dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: #e5352b; margin-inline-end: 6px; vertical-align: 1px; }
</style>
