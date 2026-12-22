<script setup lang="ts">
// The customer's chat with one store.
import { storePath } from '../../site'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { pick, t } from '../../i18n'
import { cached, keep, touched } from '../../im/local'
import { offline } from '../../im/outbox'
import { aboutPath, inPane, showAbout } from '../../im/pane'
import { typingAt, typingOf, typingText } from '../../im/typing'
import MerchantBadge from '../im/MerchantBadge.vue'
import PresenceText from '../im/PresenceText.vue'
import { useLive } from '../../live'
import ConvFindBar from '../im/ConvFindBar.vue'
import { customerChat, customerChatHide, customerChatQuiet, customerChatRead, describeChat, type CustomerChat } from '../../chat'
import { chatPush, enableChatPush, setupChatPush } from '../../webpush'
import { loadProfile } from '../me/me'
import ChatPane from './ChatPane.vue'
import ChatReport from './ChatReport.vue'
import StoreCard from '../profile/StoreCard.vue'
import '../profile/pfStrings'
import AssistBar from './AssistBar.vue'
import { clipView, currentClip } from '../../cardClip'
import { cardOptOut } from '../../cardSends'
import './chatpage.css'
import '../im/im.css'

const props = defineProps<{ slug: string }>()
const route = useRoute(), router = useRouter()
const info = ref<CustomerChat | null>(null)
const error = ref(''), note = ref('')
const menu = ref(false), reporting = ref(false)
const pane = ref<InstanceType<typeof ChatPane> | null>(null)
// read again soon after a message: the assistant's state moves with them
let soon = 0
function again() { clearTimeout(soon); soon = window.setTimeout(() => void customerChat(props.slug).then(v => { info.value = v }, () => null), 1500) }

async function load() {
  try {
    const v = await customerChat(props.slug)
    info.value = v
    void keep('info:store:' + props.slug, v) // the plain answer: a reactive copy cannot be stored
  } catch (e) {
    // without signal the heading this device kept: the kept messages show, and words wait (§8)
    const kept = offline(e) ? await cached<CustomerChat>('info:store:' + props.slug) : null
    if (kept) info.value = kept
    else error.value = (e as { code?: string }).code === 'NOT_FOUND' ? t('not_found') : (e as Error).message
  }
}
onMounted(async () => {
  if (!(await loadCustomer())) { await router.replace(loginRoute(route.fullPath, props.slug)); return }
  await load()
  void setupChatPush('customer')
  if (info.value) document.title = pick(info.value.store_name, info.value.store_name_en)
  await nextTick()
  bring()
  // Asked again every few seconds: whether the store has read (the chat
  // server's own receipt can be missed), and whether writing is still allowed.
  timer = window.setInterval(() => {
    if (document.visibilityState === 'visible' && info.value) void customerChat(props.slug).then(v => { info.value = v }, () => null)
  }, 6000)
})
let timer = 0
onBeforeUnmount(() => { clearInterval(timer); clearTimeout(soon) })
const blocked = computed(() => !info.value ? '' : info.value.muted ? describeChat('CHAT_MUTED') : !info.value.enabled ? describeChat('CHAT_CLOSED') : '')
// a card brought here, waiting above the box until tapped (Q26): a product's
// "contact the store" (?item=), or the card the customer copied (?paste=1)
function bring() {
  const q = route.query, p = pane.value
  if (!p || !info.value || info.value.muted || !info.value.enabled) return
  const item = Number(q.item), b = Number(q.b) || info.value.brand_id || 0
  if (item > 0) p.pend([{ k: 'item', id: item, ...(b ? { b } : {}) }])
  else if (q.paste) { const c = currentClip(); if (c) p.pend([c.card], [clipView(c)]) }
  if (q.item || q.paste) void router.replace({ query: {} })
}
// read up to the message the page saw (docs/READ_RECEIPT_DESIGN.md §4)
// (a failure goes back to the pane, which reports again: im/seen.ts)
async function seen(to: number) { await customerChatRead(props.slug, to); void loadProfile(); touched() }
// "no more" under one of the store's offers (docs/CARD_MESSAGE_DESIGN.md §8.3)
async function noMore(msg: string) {
  const store = info.value ? pick(info.value.store_name, info.value.store_name_en) : ''
  if (!confirm(t('mst.no_more_q', { store }))) return
  try { const out = await cardOptOut(props.slug, msg); note.value = t('mst.no_more_done', { store: out.store || store }) }
  catch (e) { error.value = (e as Error).message }
}
async function quiet() {
  menu.value = false
  if (!info.value) return
  await customerChatQuiet(props.slug, !info.value.quiet).then(() => { info.value!.quiet = !info.value!.quiet }, e => { error.value = e.message })
}
async function hide() {
  menu.value = false
  if (!confirm(t('ch.hide_confirm'))) return
  await customerChatHide(props.slug).then(() => router.replace('/messages'), e => { error.value = e.message })
}
function goBack() { if (window.history.state?.back) router.back(); else void router.replace('/messages') }
const name = computed(() => info.value ? pick(info.value.store_name, info.value.store_name_en) : '')
// the order under way, fixed under the title; one closed less than 2 hours ago stays (§6.2)
const current = computed(() => {
  const os = info.value?.orders ?? []
  const open = os.filter(o => o.open)
  const recent = os.filter(o => !o.open && o.done_at && Date.now() - Date.parse(o.done_at) < 2 * 3600 * 1000)
  const all = [...open, ...recent]
  return all.length ? { o: all[0], more: all.length - 1 } : null
})
// "正在输入…" (§6.14): heard on the customer's stream, which the inbox
// beside an open conversation already keeps open
const pane2 = inPane()
useLive(() => pane2.value ? null : '/customer/events', () => {})
const typingKey = computed(() => info.value?.thread_id ? `store:${info.value.thread_id}` : '')
const theyType = typingOf(() => typingKey.value)
// searching this conversation (§6.17): from the title's magnifier, or the information page's "搜索聊天"
const searching = ref(route.query.search === '1')
const found = typeof route.query.find === 'string' ? route.query.find : ''
async function goFound(id: string) { if (!(await pane.value?.highlight(id))) note.value = t('ix.find_gone') }
// another message of the same conversation found, while it is open beside the list
watch(() => route.query.find, f => { if (typeof f === 'string' && f && pane.value) void goFound(f) })
// the name opens the conversation's information (§6.16): beside it on a wide screen
function whoClick() {
  if (!info.value) return
  if (info.value.thread_id) showAbout(router, 'store', info.value.thread_id)
  else void router.push(storePath(info.value.slug))
}
const hours = computed(() => info.value?.open_time && info.value.close_time && info.value.open_time !== info.value.close_time ? `${info.value.open_time}–${info.value.close_time}` : '')
// the store's picture opens its card (docs/PROFILE_MOMENTS_DESIGN.md §5.3)
const card = ref(false)
</script>

<template>
  <div class="phone chatpage warm" data-testid="chat-page">
    <header class="ch-bar">
      <button :aria-label="t('back')" data-testid="chat-back" @click="goBack">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <a v-if="info" class="ch-who" :href="info.thread_id ? aboutPath('store', info.thread_id) : storePath(info.slug)" data-testid="chat-who" @click.prevent="whoClick">
        <span class="ch-ava ch-tap" role="button" tabindex="0" :aria-label="t('pf.store_ava')" :title="t('pf.store_ava')" data-testid="chat-ava"
          @click.stop.prevent="card = true" @keydown.enter.stop.prevent="card = true">{{ [...name][0] || '' }}</span>
        <span class="ch-ttl"><span class="ch-name"><b>{{ name }}</b><MerchantBadge /></span>
          <small v-if="theyType" class="ix-typing" data-testid="chat-typing">{{ typingText(theyType) }}</small>
          <small v-else :class="{ on: info.open_now }" data-testid="chat-open"><template v-if="info.presence"><PresenceText :p="info.presence" who="store" /> · </template>{{ t(info.open_now ? 'ch.open' : 'ch.closed') }}<template v-if="info.open_now && info.reply_in && !info.presence?.online"> · <span data-testid="chat-reply-in">{{ t('ch.reply_' + info.reply_in) }}</span></template><template v-else-if="hours && !(info.open_now && info.reply_in)"> · {{ hours }}</template></small></span>
      </a>
      <b v-else class="ch-who">{{ t('ch.title') }}</b>
      <span class="right row"><button v-if="info?.thread_id" class="ch-call" :aria-label="t('ix.find_in')" :title="t('ix.find_in')" data-testid="chat-find" @click="searching = !searching">
        <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="11" cy="11" r="6" /><path d="M20 20l-4.5-4.5" /></svg></button>
        <a v-if="info?.phone" class="ch-call" :href="`tel:${info.phone}`" :aria-label="t('ch.call')" :title="t('ch.call')">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.800 5.800l1.4-1.800 3.600 1.300v2.600a2 2 0 0 1-2.200 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /></svg></a>
        <button v-if="info" class="ch-call" :aria-label="t('ch.more')" :title="t('ch.more')" data-testid="chat-more" @click="menu = !menu">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></svg></button></span>
      <div v-if="menu && info" class="ch-menu" data-testid="chat-menu">
        <a v-if="info.phone" :href="`tel:${info.phone}`" @click="menu = false">{{ t('ch.call') }}</a>
        <button v-if="info.thread_id" data-testid="chat-quiet" @click="quiet">{{ t(info.quiet ? 'ch.unquiet' : 'ch.quiet') }}</button>
        <button v-if="info.thread_id" data-testid="chat-report-open" @click="menu = false; reporting = true">{{ t('ch.report_store') }}</button>
        <button v-if="info.thread_id" class="bad" data-testid="chat-hide" @click="hide">{{ t('ch.hide') }}</button>
      </div>
    </header>
    <div v-if="menu" class="ch-menu-mask" @click="menu = false"></div>
    <ConvFindBar v-if="searching && info?.thread_id" kind="store" :id="info.thread_id" @go="goFound" @close="searching = false" />
    <router-link v-if="current && current.o.token" class="ch-order" :to="`/o/${current.o.token}`" data-testid="chat-order-strip">
      <b>#{{ current.o.public_no }}</b><span>{{ t('s.' + current.o.status) }}<template v-if="current.more"> · {{ t('ix.more_orders', { n: current.more }) }}</template></span>
      <i>{{ t('ix.view') }} ›</i></router-link>
    <AssistBar v-if="info" :state="info.assist" :blocked="!!blocked" @staff="pane?.say(t('ast.to_staff_text'), { ast: 'staff' })" />
    <div v-if="error" class="banner bad" style="margin:12px">{{ error }}</div>
    <div v-if="note" class="banner ok" style="margin:12px" data-testid="chat-note">{{ note }}</div>
    <ChatPane v-if="info" ref="pane" :peer="info.peer" self="customer" :peer-read-id="info.peer_read_id" :blocked="blocked" :title="name" :unread="info.unread" :draft-key="info.thread_id ? `store:${info.thread_id}` : `store:s:${info.slug}`"
      :typing-key="typingKey" :typing="typingAt(`/customer/chats/${slug}`)" :find="found || undefined"
      :upload-path="`/customer/chats/${slug}/images`" :orders="info.orders" :brand="info.brand_id" :slug="info.slug" :card-brand="info.brand_id" :bot-owner="pick(info.store_name, info.store_name_en)" @seen="seen" @activity="again" @order="o => o.token && router.push(`/o/${o.token}`)" @optout="noMore">
      <template #top>
        <div class="ch-tip" data-testid="chat-privacy">{{ t('ch.privacy') }}<template v-if="info.assist?.on">{{ t(info.assist.remember ? 'ast.privacy_mem' : 'ast.privacy') }}</template></div>
        <div v-if="!info.open_now" class="ch-tip warn" data-testid="chat-closed-note">{{ t('ch.closed_note') }}</div>
        <div v-if="info.quiet" class="ch-tip" data-testid="chat-quiet-note">{{ t('ch.quiet_on') }}</div>
      </template>
      <template #above>
        <!-- asked only after the first message, and only when tapped -->
        <div v-if="info.thread_id && chatPush.supported && !chatPush.on && !info.quiet" class="ch-push" data-testid="chat-push">
          <span>{{ t(chatPush.denied ? 'ch.push_denied' : 'ch.push_ask') }}</span>
          <button v-if="!chatPush.denied" class="btn small primary" :disabled="chatPush.busy" data-testid="chat-push-on" @click="enableChatPush('customer')">{{ t('ch.push_on') }}</button>
        </div>
      </template>
    </ChatPane>
    <ChatReport v-if="reporting" :path="`/customer/chats/${slug}/report`" :title="t('ch.report_store')" optout @close="reporting = false"
      @done="reporting = false; note = t('ch.reported')" />
    <StoreCard v-if="card && info" :slug="info.slug" :brand="info.brand_id" :name="name" chat @close="card = false" />
  </div>
</template>
